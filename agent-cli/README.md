# Agent consumer CLI (M3-T2 / M3-T3 / M6-T9 / M6-T19)

A tiny stdlib-only Node CLI under `agent-cli/` that speaks
[M3-T1/M3-T3 protocol v1](../logic-go/PROTOCOL.md) over stdio or an existing
per-context Unix socket. It is a real agent-facing consumer, not a test
fixture: an agent sends JSON commands on stdin (one per line) and receives one
JSON response per line on stdout (the exact service response, or a clearly
marked `type:"cli_error"`).

M6-T9 adds semantic commands for the already-merged v1 ops (Dir/open-dir/
open-file/layout/attention/Code) so an agent does not have to hand-encode
`raw` requests, while keeping the original `open`/`type`/`key`/`edit`/`search`/
`save`/`quit` commands and the `raw` passthrough unchanged. M6-T19 adds
semantic `code-row` and documents the merged `code-session` create behavior.

Recent additions expose the editable region/kill-ring/clipboard commands
(`mark`, `copy`, `cut`, `cut-line`, `paste`/`yank`, `yank-roll`, `yank-text`
and aliases), Electron-Bred edit keys/commands (`delete-next-word`,
`delete-previous-word`, `capitalize-word`, `lowercase-word`, `uppercase-word`,
`transpose-words`, `transpose-chars`, `count-region`, `top-level-start`,
`top-level-end`, plus raw `key`/`edit` events for `A-d`, `A-Delete`,
`A-Backspace`, `A-BS`, `A-c`, `A-l`, `A-u`, `A-t`, `C-x t`, `A-=`, `C-A-a`,
`C-A-e`), keep `save-as`/`revert-buffer`, pass through `shell-run`
(including `command_source` line/region/code), `shell-interrupt` and shell
error responses, add semantic `man`/`man-cancel` for the bounded read-only
system man page service op, and add the stdio-only `--profile-config FILE`
service launch pass-through. Semantic indentation/comment/whitespace commands
(`indent-*`, `unindent-*`, `indent-rigidly`, `untabify`, `comment-region` /
`uncomment-region` / `toggle-comment-region`, `flush-trailing-whitespace`,
`flush-lines`, `keep-lines`, `trim`) validate JSON shape/widths/actions/patterns
at the CLI and apply the existing core command events with the same
`base_seq`/audit/role behavior as other mutations. Clipboard text, shell
command/output text, and man page text stay in the exact protocol response/view
where the service returns them; CLI errors and stderr never echo command text,
clipboard text, patterns, width/action inputs, man page content, profile
options, or capability tokens.

The latest semantic surface covers the newer context-service operations without
`raw`: `code-config` (list/status/agent/model with normalized kind/provider/
adapter aliases), `code-session` create model/provider/variant and
`action:"attach"` (normalized session/adapter aliases), `code-row`
`action_index` for `activate`, `save-all`, `close-buffer`, read-only
`view-range`/`view-point`, `goto-home`/`goto-definition`, command-role
`lifecycle` (status/quit) and `restore-save`. Layout commands forward
`tab.tab_index` and `pane` `split`/`edge`/`orientation`/`ratio`/`delta` with CLI
type validation; `dir` documents and proves bulk `copy-marks`/`delete-marks`;
`bury` is documented; and read-only `code-mounts` forwards optional `work` with
no `base_seq` (plus additive stdio `--opencode-mounts-fixture`/
`--opencode-supervisor` service pass-through). New semantic commands accept only
their documented fields, normalize alias spellings to one canonical wire field,
and report alias conflicts or bad JSON shapes as `cli_invalid_command` without
echoing input values, paths, secrets, or tokens. `raw` and existing commands
remain unchanged. Todo 068 adds semantic symbol-navigation commands
(`symbol-at-point`, `definition`, `references`, `workspace-symbol`,
`symbol-cancel`) with structured JSON candidates/provenance (candidate ids,
kinds/roles/scopes, safe root-relative paths, root ids/aliases, providers,
confidence/rank, limits/revision/index_revision), no query/symbol echo in CLI
errors/logs, and read-only `capability_denied` parity.

Todo 073 adds semantic `top` and `processes` commands for the 058/059
read-only processes surface (`logic-go/PROCESSES.md`, `PROTOCOL.md`). The CLI
requests the `processes` capability in `hello`: edit/command stdio sessions are
host-authorized by default, host socket sessions still require the service
`host_token` (which the CLI never reads), `read-only` is always denied, and
`--processes-access socket|off` follows the service policy. `top` opens or
focuses the singleton `top` processes tab/split (mutating layout; tracked
`base_seq`), and `processes` covers `sort`, `filter`, `clear-filter`, `move`,
`select`, `scroll`, `refresh`, `tick`, and `close`. Mutating actions send
tracked `base_seq`; read-only `refresh`/`tick` send no `base_seq` and keep
`seq` unchanged. No process action/signal ops are exposed (todo 063 is
owner-gated), rows never contain `environ`, and todo 120 rows include the
bounded/redacted `cmdline`/`cmdline_truncated` fields by default (`full`
display mode, short `comm` after service `toggle-command`), additive procps
row/summary fields (`user`/`uid`/`pr`/`ni`/`virt_bytes`/`shr_bytes`/
`time_ticks`, `summary.clock_time`/`users`/`cpu.per_cpu[]`/`memory.
buff_cache_bytes`) and procps columns plus trailing attribution columns; raw
cmdline/secret/environ values are never echoed, and structured
role/capability/visibility/conflict errors pass through unchanged without
client-side data/defaults/filtering. Additive stdio-only service pass-through
flags `--proc-root PATH`, `--proc-tick-ms N`, `--proc-manual-tick`, and
`--processes-access MODE` select the fixture procfs root/sampler for
deterministic checks.

In stdio mode it launches `logic-go/trich-service --protocol stdio
--protocol-version 1`. In socket mode it connects to a running headless context
service with `--socket PATH` and a capability token (`--token-file`,
`--token-env`, or `TRICH_AGENT_TOKEN`), or with `--runtime DIR` (alias
`--runtime-dir`, env `TRICH_AGENT_RUNTIME`) to a live `trich` runtime
layout (`DIR/context.sock` + `DIR/token`), presenting the token in `hello` and
never spawning or stopping the context. No window, npm install, or dependencies
are involved. The Go service is the existing wrapper; it builds on demand with
the baked Go toolchain (`GO=/path/to/go` overrides it because the wrapper
inherits the CLI's environment). `--bin PATH` / `TRICH_AGENT_BIN` selects
another binary path for stdio mode.

## Files

- `agent-cli.mjs` — executable CLI: JSONL command interpreter, `base_seq`
  tracking, audit defaults (`source`/`actor`), conflict/error output, exit codes.
- `context-session.mjs` — stdlib-only JSONL request/response matching session
  library supporting both stdio child spawn and Unix-socket connection to an
  existing context service (same request()/close() API).
- `demo.mjs` — repeatable stdio proof (headless edit/search/save with contract
  check, window-edit conflict/retry, stale-save no-write, quit/EOF, CLI errors).
  Run `node agent-cli/demo.mjs`.
- `semantic-demo.mjs` — repeatable M6-T9/M6-T19 semantic proof against a temp
  headless stdio service with the deterministic opencode fixture: open/edit/
  search/save, open-file create/line/col/split, Dir default hidden/backup
  hiding plus show-hidden/show-backups toggles and filter/sort/marks/reveal/
  move/select/enter/up/back/refresh/file ops, duplicate-tab `tab_index`
  select/close and `pane` split/max/close/resize (ratio/delta/edge), bulk
  `dir` `copy-marks`/`delete-marks` (recursive/dir/conflict/errors),
  read-only `code-mounts` fixtures/`supervisor_unavailable`/errors,
  focus/tab/pane/history/view-scroll, attention list/next/prev/focus, Code
  prompt/steer/interrupt/permission/question, `code-session` create,
  `code-row` move/select/activate (open-file/focus/no_row_action/errors),
  `raw` passthrough, CLI/service errors, stale conflict/re-read/retry, and
  read-only role denials, plus the todo 073 `top`/`processes` fixture procfs
  success/refresh/tick/stale-conflict/CLI-validation/read-only/off-mode cases.
  Run `node agent-cli/semantic-demo.mjs`.
- `symbols-demo.mjs` — focused stdio proof for the todo 068 semantic symbol
  commands: multi-root gvmd+gvm-libs `symbol-at-point` (word/position/
  occurrence/candidates/providers/limits), `definition` (pure query,
  ambiguous open, open candidate_id cross-root, invalid candidate),
  `references` (reference-only and include_declaration), `workspace-symbol`
  (query never echoed, kind array/root/scope/limit/truncation, secret query
  empty, position-field/type/unknown-field CLI validation), `symbol-cancel`
  (all + unknown), read-only denials, and no absolute path/secret/token
  leakage. Run `node agent-cli/symbols-demo.mjs`. This is the headless
  agent/CLI path used by the omnisearch handoff
  (`logic-go/OMNISEARCH-HANDOFF.md`); the same service `workspace-symbol` op
  is also exercised headlessly against the deterministic expected snapshot by
  `logic-go/symbol-index-check.mjs`.
- `socket-demo.mjs` — repeatable socket proof: headless context service +
  agent CLI over the socket edit/search/save with contract check, wrong
  token/role denial, a separate window connection causing a structured
  conflict/re-read/retry, stale-save no-write, and command lifecycle status +
  explicit quit cleanup. Run `node agent-cli/socket-demo.mjs`.
- `runtime-demo.mjs` — repeatable `--runtime DIR` proof against a temp headless
  service in the `trich` runtime layout (`context.sock` + `token`, 0600):
  edit/search/save with `TRICH_AGENT_*` unset, `--runtime-dir`/env alias, wrong
  token and token/socket safety errors, conflicting-option rejection, token
  non-leak, and command-role quit cleanup. Run
  `node agent-cli/runtime-demo.mjs`.
- `workspace-search-demo.mjs` — focused stdio proof for the semantic
  `workspace-search` command: literal/regex/subdir/case selection, invalid
  regex/type errors with no query leakage, and read-only denial. Run
  `node agent-cli/workspace-search-demo.mjs`.
- `man-demo.mjs` — focused stdio proof for the semantic `man`/`man-cancel`
  commands: installed `man`/`test` reads with plain text, sections, links and
  unchanged `seq`, missing/unsafe/ambiguous structured errors without path or
  input leakage, read-only role allowed, CLI type validation and `--help`.
  Run `node agent-cli/man-demo.mjs`.
- `feature-demo.mjs` — repeatable stdio + socket proof for the newer features:
  mark/copy/cut/cut-line/paste/yank/yank-roll/yank-text and clipboard payloads,
  save-as/revert-buffer, shell-run `command_source` line/region/code,
  shell-interrupt/shell errors, `--profile-config` pass-through, strict CLI
  validation/read-only denial, and no command/clipboard/profile/token leakage.
  Run `node agent-cli/feature-demo.mjs`.
- `editops-demo.mjs` — focused stdio + socket proof for the semantic
  indentation/comment/whitespace commands: indent/unindent/rigid/untabify/
  comment/trailing/filter/trim, mark region handling, byte-exact CRLF/tab save
  and single-step undo/redo, strict CLI validation and redacted regex errors
  (no input/pattern leakage), stale `base_seq` conflict/re-read/retry with
  audit pass-through, read-only denials, and `--runtime` socket edit/save/quit
  cleanup. Run `node agent-cli/editops-demo.mjs`.
- `parity-demo.mjs` — focused stdio + command-role socket proof for the newer
  service ops exposed semantically: `code-config` list/status/agent/model and
  aliases/conflicts, `code-session` create model variants and `attach`,
  `code-row action_index`, `save-all`, `close-buffer`, read-only
  `view-range`/`view-point`, `goto-home`/`goto-definition`, `lifecycle`
  status/quit, and `restore-save` with `--restore-file`; covers success
  shapes, strict CLI validation with no value/path/token leakage, stale
  `base_seq` conflict/re-read, read-only/edit/command role denials,
  `no_mutation`/seq stability, workspace untouched on errors, and todo 073
  `processes` stdio fixture/socket default host-visibility denial coverage.
  Run `node agent-cli/parity-demo.mjs`.
- `README.md` — this usage/transcript document.

## Usage

```sh
# Spawn a stdio service (M3-T2 mode):
node agent-cli/agent-cli.mjs --session ses_123 [script.jsonl|-]

# Connect to an existing per-context socket (M3-T3 mode):
node agent-cli/agent-cli.mjs --socket PATH --token-file TOKEN \
  --role edit --session ses_123 [script.jsonl|-]

# Connect to a live trich runtime directory (context.sock + token):
bin/trich --runtime /path/to/runtime
node agent-cli/agent-cli.mjs --runtime /path/to/runtime \
  --role edit --session ses_123 [script.jsonl|-]
# Equivalent: --runtime-dir DIR, or TRICH_AGENT_RUNTIME=DIR with no flag.
# Also works against a headless service started with
#   --service socket --runtime-dir DIR ...
```

Options:

| option | meaning |
| --- | --- |
| `--bin PATH` | `trich-service` / wrapper path for stdio mode (env `TRICH_AGENT_BIN`; default `logic-go/trich-service`) |
| `--runtime DIR` | socket-mode shortcut for a live `trich` runtime layout: socket `DIR/context.sock`, token file `DIR/token` (alias `--runtime-dir`; env `TRICH_AGENT_RUNTIME`) |
| `--socket PATH` | connect to an existing context socket instead of spawning stdio (env `TRICH_AGENT_SOCKET`) |
| `--token-file PATH` | capability token file for `--socket`, regular file owned by current user with no group/other access (0600) (env `TRICH_AGENT_TOKEN_FILE`) |
| `--token-env VAR` | read capability token from env var `VAR` (env `TRICH_AGENT_TOKEN_ENV`; `TRICH_AGENT_TOKEN` also accepted) |
| `--session ID` | audit session; `--actor` defaults to `agent:<ID>` (env `TRICH_AGENT_SESSION`) |
| `--actor VALUE` | explicit audit actor (env `TRICH_AGENT_ACTOR`; default `agent:cli` without `--session`) |
| `--source VALUE` | audit source (env `TRICH_AGENT_SOURCE`; default `agent`) |
| `--context-id ID` | service `--context-id` |
| `--role ROLE` | `hello` role: `read-only` \| `edit` \| `command` (default `edit`; stdio mode also passes `--role` to the spawned service) |
| `--subscribe-queue N` | service `--subscribe-queue` (stdio mode) |
| `--dir-watch-interval MS` | service `--dir-watch-interval` (stdio mode; `0` disables the watcher) |
| `--profile-config FILE` | service `--profile-config` trich-init/v1 profile config (stdio mode only; rejected with `--socket`/`--runtime`) |
| `--opencode-fixture FILE` | service `--opencode-fixture` deterministic fixture events JSONL (stdio mode) |
| `--opencode-url URL` | service `--opencode-url` live opencode adapter URL (stdio mode) |
| `--opencode-token-env VAR` | service `--opencode-token-env` env var *name* for the opencode bearer token (stdio mode; the CLI never reads or prints its value) |
| `--opencode-mounts-fixture FILE` | service `--opencode-mounts-fixture` deterministic `code-mounts` candidates JSON (stdio mode) |
| `--opencode-supervisor PATH` | service `--opencode-supervisor` container supervisor path (stdio mode) |
| `--proc-root PATH` | service `--proc-root` procfs root (default `/proc`; fixture path for checks; stdio mode; non-empty path without control characters) |
| `--proc-tick-ms N` | service `--proc-tick-ms` sampler interval integer `1..60000` (stdio mode; default 1000) |
| `--proc-manual-tick` | service `--proc-manual-tick` test-only deterministic virtual clock (stdio mode) |
| `--processes-access MODE` | service `--processes-access` `host` \| `socket` \| `off` (stdio mode; default `host`) |
| `--timeout MS` | per-request timeout (default 30000) |
| `--help` | usage |

`--runtime` resolves to `--socket DIR/context.sock --token-file DIR/token`; it
is a usage error (exit `2`) to combine it with `--socket`, `--token-file`, or
`--token-env` (including their `TRICH_AGENT_SOCKET` / `TRICH_AGENT_TOKEN_FILE` /
`TRICH_AGENT_TOKEN_ENV` environment forms), a non-empty `TRICH_AGENT_TOKEN`, or
the stdio-only launch options (`--bin`, `--context-id`,
`--subscribe-queue`, `--dir-watch-interval`, `--profile-config`,
`--opencode-*`, `--proc-root`, `--proc-tick-ms`, `--proc-manual-tick`,
`--processes-access`). Missing/unsafe
runtime state (missing directory/socket/token, non-regular/symlink token file,
wrong owner, group/other token permissions) is also a clear usage error; token
values are never printed. Stdio mode spawns the service with the agent-cli
process current directory as the buffer launch cwd; the remaining service launch
options remain stdio-only as before.

Commands are JSON objects with a string `op`. Optional `id` is forwarded to the
service and echoed in the response. Blank input lines are ignored. EOF closes
the service cleanly (exit 0).

| `op` | fields | behaviour |
| --- | --- | --- |
| `hello` | — | cached handshake response (does not re-send) |
| `view` / `seq` | — | op `view`: structured snapshot + current `seq` |
| `state` | — | op `state`: canonical `state`/`frame` + `view` + `seq` |
| `open` | `path`, optional `base_seq` | op `open` |
| `type` | `text`, optional `base_seq` | apply `["type", text]` |
| `key` | `keys`, optional `base_seq` | apply `["key", keys]` (e.g. `"A->"`, `"C-x C-s"`, `"Enter"`) |
| `edit` | `event:[...]` or `events:[[...],...]`, optional `base_seq` | apply one or more event arrays |
| `mark` | optional `action` (`set` default, `unset`, `exchange`, `toggle`), optional `base_seq` | apply editable mark command (`set-mark`/`unset-mark`/`mark-exchange`; `toggle` sends `C-space`) |
| `set-mark` / `mark-set`, `unset-mark` / `mark-unset`, `mark-exchange` / `exchange-mark`, `toggle-mark` | optional `base_seq` | aliases for `mark` actions |
| `copy`, `cut`, `cut-line`, `paste` / `yank`, `yank-roll` / `paste-roll`, `kill-line` | optional `base_seq` | apply editable region/clipboard command; copy/cut/cut-line responses include the service's bounded `clipboard:{action,text,bytes}` payload |
| `yank-text` / `paste-text` | `text`, optional `base_seq` | apply external clipboard `yank-text <text>` (bounded by the service kill ring) |
| `region-edit` | `action` (`set-mark`, `unset-mark`, `mark-exchange`, `toggle-mark`, `copy`, `cut`, `cut-line`, `paste`/`yank`, `yank-roll`, `yank-text`), optional `text` for `yank-text`, optional `base_seq` | alias dispatcher for the same editable region/clipboard event arrays |
| `indent-line` / `indent-region` / `indent-buffer` | optional `width` (integer `1..16` or `"tab"`/`"tabs"` for indent), optional `base_seq` | apply `["command","indent line|region|buffer", width?]`; default 2 spaces, non-blank lines only, region uses mark..point |
| `unindent-line` / `unindent-region` / `unindent-buffer` | optional `width` (integer `1..16`), optional `base_seq` | apply `["command","unindent line|region|buffer", width?]`; removes one tab or up to `width` spaces (default 2) |
| `indent-rigidly` (alias `indent-rigid`) | optional `width` or `count` (integer `1..16`), optional `base_seq` | apply `["command","indent rigidly", width?]`; prepends N spaces (default 1) to non-blank region/point lines |
| `untabify` | optional `width` (integer `1..16`, default 8), optional `base_seq` | apply `["command","untabify", width?]` expanding tabs at column stops on region or whole buffer |
| `comment-region` | optional `action` (`comment` default, `uncomment`, `toggle`), optional `base_seq` | apply comment/uncomment/toggle comment region; token from file extension/name (JSON/CSS/HTML/Markdown no-op), blank lines and CRLF/UTF-8 preserved |
| `uncomment-region` / `uncomment`, `toggle-comment-region` / `toggle-comment` | optional `base_seq` | apply `uncomment region` / `toggle comment region` |
| `flush-trailing-whitespace` (aliases `flush-trailing`, `delete-trailing-whitespace`) | optional `buffer`/`all` boolean, optional `base_seq` | apply `["command","flush trailing whitespace", "buffer"?]`; region, point line..EOF, or whole buffer when `buffer`/`all` is true; CRLF kept |
| `flush-lines` / `keep-lines` | `pattern` (or alias `needle`), optional `regex` boolean, optional `base_seq` | apply `["command","flush lines|keep lines", pattern]` (or `... regex` when `regex:true`); required non-empty pattern <=1024 bytes, literal substring default, Go RE2 regex opt-in |
| `flush-lines-regex` / `keep-lines-regex` | `pattern` (or alias `needle`), optional `regex:true`, optional `base_seq` | regex line-filter aliases (same 1024-byte cap) |
| `trim` | optional `base_seq` | apply `["command","trim"]` removing whitespace around point on the current line |
| `delete-next-word` / `delete-previous-word` | optional `base_seq` | apply `["command","delete next word|delete previous word"]`; removed text enters the bounded kill ring and responses include the `clipboard:{action:"delete-word",text,bytes}` payload |
| `capitalize-word` / `lowercase-word` / `uppercase-word` | optional `base_seq` | apply CodeMirror-group word casing (`capitalize word`/`lowercase word`/`uppercase word`) |
| `transpose-words` / `transpose-chars` | optional `base_seq` | apply word/char transposition (mirrors `A-t` / `C-x t`) |
| `count-region` | optional `base_seq` | apply non-mutating `count region` echo (`Region has L lines, W words, C characters`) |
| `top-level-start` / `top-level-end` | optional `base_seq` | apply parser-free top-level line navigation (`top level start|end`) |
| `search` | `text`, optional `base_seq` | apply `["key","C-s"]` then `["type",text]` (advances `seq` twice) |
| `save` | optional `path`, optional `base_seq` | op `save` |
| `save-as` | `path`, optional `overwrite`, `view`, `base_seq` | op `save-as` (path attempt including absolute/`..`/symlink/outside-workspace paths; existing targets need `overwrite:true`) |
| `save-all` | optional `overwrite` boolean, `base_seq` | op `save-all`: save every modified editable file-backed buffer atomically; per-file `file_changed_on_disk` needs `overwrite:true`; returns `save_all` summary (`total`/`saved`/`failed`, safe names/views/items/failures) and is a `noop:true` no-seq-bump success when nothing is dirty |
| `revert-buffer` | optional `view`, `base_seq` | op `revert-buffer` (reload editable buffer from disk, no write) |
| `close-buffer` | optional target one of `view`/`session`/`path`/`dir`, `base_seq` | op `close-buffer`: close the focused or targeted editable document/Dir listing view (returns `closed_view_id`/`closed_kind`/fallback focus; non-editable targets return `unsupported_view_kind` with `no_mutation:true`; unknown targets `view_not_found`; filesystem untouched) |
| `open-file` | `path`, optional `line`, `col`, `open_in`, `orientation`, `create`, `base_seq` | op `open-file` (path attempt including absolute/`..`/symlink/outside-workspace paths; `line`/`col` 1-based, `open_in:"current"\|"split"`, `create:true` creates a missing file with `O_EXCL`) |
| `open-dir` | optional `path`, `open_in`, `orientation`, `show_hidden`, `show_backups`, `base_seq` | op `open-dir` listing surface (`path` defaults `.`); hidden dotfiles and `~` backup names are hidden by default like Electron Bred, optional booleans set visibility on open/reopen |
| `dir` | optional `action` (`refresh` default; `show-hidden`, `show-backups`, `filter`, `sort`, `mark`, `clear-marks`, `delete-marks`, `copy-marks`, `reveal`, `move`, `select`, `enter`, `up`, `back`, `open`, `create`, `mkdir`, `rename`, `delete`, `copy`, `chmod`, `touch`, `link`), `view`, `pane`, `delta`, `index`, `row`, `value`, `path`, `name`, `from`, `to`, `content`, `mode`, `target`, `link`, `dest`, `destination`, `source`, `recursive`, `open_in`, `orientation`, `toggle`, `show_hidden`, `show_backups`, `base_seq` | op `dir` listing state/navigation/workspace file ops (`chmod` mode string octal/symbolic, `touch` existing file/dir, `link` target + destination); `show-hidden`/`show-backups` toggle visibility (or set it with the optional boolean fields), and generic `show_hidden`/`show_backups` booleans set visibility alongside another action. Bulk marks: `delete-marks` removes all marked paths and `copy-marks` copies all marked paths into the existing destination directory `to`; directories require `recursive:true`, sources/destinations are prevalidated before any delete/copy so conflicts/unsupported entries produce no partial mutations, and both are edit-role/`base_seq` ops returning `target`/`marks` with files/marks/`seq` unchanged on structured errors (`invalid_request`/`not_found`/`not_empty`/`already_exists`/`invalid_path`/`conflict`) |
| `goto-home` | optional `replace` boolean (default true), optional `open_in`, `base_seq` | op `goto-home`: canonicalize and open/replace `$HOME` as an ordinary absolute Dir listing (displayed with `~`/`~/...` labels and title); the response path is the canonical absolute HOME path; missing/symlink/unreadable HOME errors pass through with no mutation |
| `goto-definition` | optional `base_seq` | op `goto-definition`: resolve the identifier at the focused editable buffer point from `TAGS.mjs`/`tags`/`TAGS`, open the attempted target (absolute/`..`/symlink/outside-workspace paths allowed with OS semantics) and return `word`/`path`/`line`/`col`/`tag`/`point`/`view`; `no_word`/`missing_tag`/`no_tags`/`not_editable`/`tag_path_escapes`/`tag_unreadable` pass through with no mutation or secret/content leak |
| `symbol-at-point` | optional `view`, `path`, `line`, `col`, `content_revision`, `limit`/`max_results`, `timeout_ms` | op `symbol-at-point` (read-only identifier query; structured `word`/`position`/`occurrence`/`candidates`/`status`/`providers`/`limits`; no `base_seq`, never mutates) |
| `definition` | optional `symbol`, `view`, `path`, `line`, `col`, `content_revision`, `limit`/`max_results`, `timeout_ms`, `open`, `open_in`, `orientation`, `candidate_id` | op `definition` (pure query by default; `open:true` opens unique/selected candidate cross-root; ambiguous returns `opened:false`/`selected:null` with no seq bump; no `base_seq`) |
| `references` | optional `symbol`, `view`, `path`, `line`, `col`, `content_revision`, `include_declaration`, `limit`/`max_results`, `timeout_ms` | op `references` (bounded ranked reference candidates across active roots; `role:"reference"` plus declarations/definitions with `include_declaration:true`; no `base_seq`) |
| `workspace-symbol` | required `query`, optional `kind` (string or array of strings), `root_id`, `scope`, `limit`/`max_results`, `timeout_ms` | op `workspace-symbol` (bounded fuzzy/prefix symbol search across active roots; response never echoes `query`; kind/root/scope filters and truncation; no `base_seq`) |
| `symbol-cancel` | optional `query_id` (`symbol-N`), `request_id` (string or integer) | op `symbol-cancel` (cancel matching running symbol queries owned by this client; all with neither; no `base_seq`; response `{ok,cancelled,cancelled_count,query_ids}`) |
| `focus` | one of `view`/`session`/`path`/`dir`/`pane`, optional `base_seq` | op `focus` |
| `bury` | optional target `view`/`session`/`path`/`dir`, `base_seq` | op `bury`: demote the focused or targeted view in the MRU ring and focus the next entry (returns `action:"bury"`, `changed`, `buried`, `focus`, `ring`) |
| `tab` | optional `action` (`select` default, `next`, `prev`, `close`), target `view`/`session`/`path`/`dir`, optional `pane`, `tab_index` (non-negative integer), `base_seq` | op `tab`: select/cycle/close tabs in a pane; duplicate occurrences are addressed with `tab_index` and tracked by layout `active_tab_index`; closing the last/only visible tab keeps the live tab, panes, views, focus and ring in the hidden-bar/tabless state (`tabs:1`, `active_tab_index:0`, `tab_bar_hidden:true`, `seq++`) and the bar returns only when a new tab opens; malformed `tab_index` fails as `cli_invalid_command`, service errors (`view_not_found`, `invalid_request`, `pane_not_found`, `conflict`, `capability_denied`) pass through with no client-side mutation |
| `pane` | optional `action` (`focus` default, `split`, `close`, `max`, `resize`), optional `orientation`, `split` (string split path), `edge`, target `view`/`session`/`path`/`dir`, optional `pane`, `ratio` or `delta` (finite numbers, for `resize`), `base_seq` | op `pane`: `split` duplicates the target/active view into a new focused pane; `close` removes a pane (`last_pane` with no mutation for the sole pane); `max` collapses other panes preserving the target/active pane; `resize` takes exactly one of `ratio` or `delta` with optional `split`/`pane`/`orientation`/`edge` and returns `split`/`orientation`/`ratio`/`previous_ratio`/`changed` (unchanged ratio `changed:false`/`no_mutation:true` no-op); non-finite numeric CLI types fail as `cli_invalid_command`, service errors (`view_not_found`, `split_not_found`, `pane_not_found`, `last_pane`, `invalid_request`, `conflict`, `capability_denied`) pass through with no client-side mutation |
| `history` | optional `action` (`back` default, `forward`), optional `pane`, `base_seq` | op `history` |
| `view-scroll` | target `pane` or `view`/`session`/`path`/`dir`, optional `x`, `y`, `dx`, `dy`, `base_seq` | op `view-scroll` |
| `view-range` | optional target `view`/`session`/`path`/`dir`, optional `start_line` (non-negative int, default 0), optional `count` (positive int, default 64, service caps at 256) | op `view-range`: read-only bounded line range for nonvisible lines; CLI validates target/range types and returns `{ok,view_id,kind,title,start_line,lines,line_count,content_revision,limits,truncated?}`; read-only roles allowed, no `base_seq` sent, `seq`/state/files unchanged |
| `view-point` | optional target `view`/`session`/`path`/`dir`, required `line` (0-based non-negative int <= 1073741824), optional `col` (0-based display cell non-negative int <= 1073741824, default 0) | op `view-point`: read-only click mapping for editable views; returns `{ok,view_id,line,col,offset,line_start,line_end,line_count,content_revision}`; non-editable targets return `read_only_view`; read-only roles allowed, no `base_seq` sent, `seq`/state/files unchanged |
| `attention` | optional `action` (`next` default, `prev`, `focus`, `list`), optional `index`, `attention_id`, `kind`, `base_seq` | op `attention`; `list` is non-mutating but still sends `base_seq` (service precondition). Use `attention_id` to select an exact attention id/`row_id` because the envelope `id` key is the request id |
| `code-prompt` | `text`, optional `session`, `base_seq` | op `code-prompt` (`session.prompt`, delivery `queue`) |
| `code-steer` | `text`, optional `session`, `base_seq` | op `code-steer` (`session.prompt`, delivery `steer`) |
| `code-interrupt` | optional `session`, `base_seq` | op `code-interrupt` (`session.interrupt`) |
| `code-permission` | optional `session`, `request_id` (default pending), `decision` (`once`/`always`/`reject`), `base_seq` | op `code-permission` |
| `code-question` | optional `session`, `form_id` (default pending), `answer` object, `cancel` bool, `base_seq` | op `code-question` |
| `code-session` | optional `action` (`create` default, `attach`, `delete`, `close`, `list`), `title`, `agent`, `parent`, create `model`/`provider` (`provider_id`/`providerID` aliases), `variant`, attach/delete `session` (`session_id` alias), optional `adapter` (`adapter_id` alias), list `show_subagents`/`limit`, `base_seq` | op `code-session`: `create` creates a native main Code session via the adapter, adopts/focuses its view, increments `seq`, and returns `session_id`/`title`/`agent`/`adapter`/`view_id`/`focus`/`created` plus additive `model`/`provider`/`variant` when selected (unknown model/provider/variant return structured `model_not_found`/`variant_unsupported` with no mutation); `attach` fetches/replays an existing fixture/HTTP session idempotently, focuses its view, increments `seq`, and returns `attached:true`/`created`/`session_id`/`title`/`agent`/`model`/`provider`/`variant`/`adapter`/`view_id`/`focus` (a closed per-buffer session from the catalog instead returns `pending:true`/`reopened:true` and restarts its container, settling via events); `list` is read-only and returns live plus closed catalog/adapter session rows; conflicting provider/session/adapter aliases fail at the CLI with `cli_invalid_command`; validation/adapter errors, stale `base_seq`, and read-only denials pass through with no mutation (`parent` is forwarded but the current service rejects it as unsupported `invalid_request`) |
| `code-row` | optional `action` (`move` default, `select`, `activate`), target `session`/`view`, optional `row_id`, `index`, `delta`, `action_index` (non-negative int, only with `activate`), `base_seq` | op `code-row` (M6-T4+M6-T7 action_index): external Code row cursor/selection/activation; default `move` advances by 1, explicit `delta`/`index` clamps deterministically; `select` needs `index` or `row_id`; `activate` runs the selected row's action (diff/tool `open-file` at exact new-file line/col, or focus fallback for permission/question/tool-error rows), and `action_index` selects a specific row action; CLI rejects negative/non-integer `action_index` and any `action_index` outside `activate` as `cli_invalid_command` without mutation, while out-of-range/non-activatable actions let the service return structured `invalid_request`/`no_row_action`; `no_row_action`/`no_rows`/`row_not_found`/`session_not_found`/`view_not_found`/`invalid_request` pass through with no mutation |
| `code-config` | optional `action` (`list` default, `status`, `agent`, `model`), list `kind` (`item`/`catalog` aliases: `all` default, `agents`, `models`), target `session`/`view` or `adapter` (`adapter_id` alias), `agent` for `agent`, `model`/`provider` (`provider_id`/`providerID` aliases)/`variant` for `model` (empty variant clears), `base_seq` for mutating actions | op `code-config`: `list` returns sanitized bounded `agents` and/or `models` plus `adapter`/`adapter_id`; `status` returns the resolved view/session `view_id`/`session_id`/`agent`/`model`/`provider`/`variant`/`status`/`adapter`; `agent`/`model` validate against the catalog, switch selection, increment `seq`, and return selection plus `view`; `list`/`status` send no `base_seq` (edit-role still required), while `agent`/`model` send explicit/tracked `base_seq`; alias conflicts and bad types fail as `cli_invalid_command` without echo, service errors (`session_not_found`, `session_required`, `adapter_unavailable`, `code_unavailable`, `model_unavailable`, `model_not_found`, `variant_unsupported`, `agent_not_found`, stale `conflict`) pass through with no mutation, and read-only roles get `capability_denied` |
| `code-mounts` | optional `work` string (workspace-relative directory, default `.`) | op `code-mounts`: read-only (read-only+ roles allowed) container mount candidate listing; sends no `base_seq`, returns the service response unchanged (`work`, `candidates`, `defaults`), and passes structured errors (`supervisor_unavailable`, `invalid_request`, role errors) through without echoing paths/secrets beyond the service payload |
| `shell-run` | optional `action` (`run` default, `rerun`), `view`, `surface` (`shell`/`compile`), `command`, `command_source` (`command` default, `line`, `region`, `code`), `line`, `col`, `start_line`, `end_line`, `cwd`, `timeout_ms` (positive int; omitted means no timeout), `base_seq` | op `shell-run`: bounded async command in a read-only output view; `command_source` resolves line/region/code from the focused editable buffer (or explicit `view`); `rerun` needs an existing output `view`; command/output and errors are returned/passed through without CLI-side echoing |
| `shell-open` | (no fields; `base_seq` sent) | op `shell-open`: open/reuse (or restart exited/restored) the singleton persistent interactive Shell buffer (`output`/`shell`, `output.interactive:true`), returning `view`/`view_id`/`shell`/`reused`/`started`; output text/history/secrets remain service/restore-safe |
| `shell-input` | optional `action` (`enter` default/`input`/`run`, `history`, `previous`, `next`, `clear`, `rerun`), `direction` (`previous`/`next` for history), `view`, `input` (single-line string), `base_seq` | op `shell-input`: submit the current prompt line (or explicit single-line `input`), recall/restore command history, clear the transcript to `$ `, or restart an exited shell; busy/exited/invalid requests pass through as structured `event_failed`/`invalid_request` with `no_mutation:true` |
| `shell-interrupt` | optional `view`, `base_seq` | op `shell-interrupt`: cancel the focused or specified running shell/compile output command (for interactive Shell sends SIGINT to the command's descendant processes while keeping the persistent shell alive) |
| `shell-error` | optional `action` (`next` default, `prev`, `line`), optional `view`, `line` (required for `line` action), `base_seq` | op `shell-error`: select the next/previous compiler/tool diagnostic parsed from a shell/compile output view (stop at ends, skip missing/directory/binary/escaping targets) or the diagnostic on a 0-based output `line`; returns `error_nav:true` with `status` (`selected`, `no_errors`, `end`, `start`, `missing_file`, `not_file`, `binary_file`, `no_diagnostic_on_line`, etc.) and current diagnostic fields; the host then opens the file via its existing `open-file` replace request |
| `workspace-search` | `query` or `pattern`, optional `path`/`prefix`/`subdir`, `regex`, `mode`, `case_sensitive`, `ignore_case`, `max_results`/`limit`, `timeout_ms` | op `workspace-search`: bounded async workspace text search (literal safe default, regex opt-in, default 200 matches cap, 1 MiB file/per-file caps, binary/symlink escape skip, edit role required). The CLI waits for the service's single final response; no `base_seq` is sent and `seq`/views/restore state are untouched. Errors never echo query content |
| `workspace-search-cancel` | optional `search_id`, `request_id` | op `workspace-search-cancel`: cancel one running search (by assigned `search_id` or original request `request_id`) or all for this client; the cancelled search still returns one `ok:true` partial response with `cancelled:true` |
| `man` | `page`, optional `section` (string or int), `timeout_ms` | op `man`: bounded async read-only system man page read (safe lowercase page token max 64 bytes, section 1..9 with optional lowercase suffix, default 5000 ms timeout max 30000). Returns the service's structured response with bounded UTF-8 `text`/`lines`, `title`/`section`/`path`, `sections[]` and `links[]`, caps/truncation and `status` (`ok`/`timed_out`/`cancelled`); missing/unsafe/ambiguous/failure codes pass through without echoing input, paths, secrets or page text. Read-only+ roles allowed; no `base_seq` is sent and `seq`/views/restore state are untouched |
| `man-cancel` | optional `man_id`, `request_id` | op `man-cancel`: cancel one running man read (by assigned `man_id` `man-N` or original request `request_id`) or all for this client; the cancelled read still returns one `ok:true` response with `cancelled:true,status:"cancelled"` |
| `top` | optional `open_in` (`current` default, `split`), optional `orientation` (`vertical` default, `horizontal`), optional `base_seq` | op `top`: open/focus the context's singleton non-editable `processes` view (`kind:"processes"`, `surface:"top"`, `title:"top"`); when absent creates `view-N` and starts sampling, when present reuses the view/sampler (split always adds a focused pane occurrence; current reuses/selects the active-pane tab). Role `edit` (or `command`) plus granted `processes` capability; mutating layout op (`seq++`) and sends tracked `base_seq`; returns `created`, `view_id`, `focus`, `pane`, `processes` payload and snapshot `view`; capability/role/stale-conflict errors pass through with no mutation |
| `processes` | required `action`; optional target `view`; action fields below | op `processes` structured table/view-config op for the singleton processes view (target defaults to focused `processes` view, then singleton; unknown `view` -> `view_not_found`, no/missing target or non-processes target -> `processes_required`). Role `edit` (or `command`) plus granted `processes` capability; read-only roles and ungranted host-socket/container connections get `capability_denied` (`capability:"processes"`/`mode`/`no_mutation:true`), etc. Actions: `sort` (`key` required one of `pid`/`ppid`/`user`/`pr`/`ni`/`virt_bytes`/`rss_bytes`/`shr_bytes`/`comm`/`state`/`cpu_pct`/`mem_pct`/`time`/`threads`/`profile`/`context`/`kind`/`ref`; optional `direction:"asc"|"desc"`; optional `toggle` bool) mutating; `toggle-cpu-lines`/`toggle-mem-lines` (optional `visible` bool / `toggle` bool default true; per-view `show_per_cpu`/`show_mem_lines` default true, restore default true, `changed:false`/`no_mutation:true` no-op on same value, invalid type -> `invalid_request`) mutating; `toggle-command` (optional `mode:"full"|"comm"`, `toggle`; default `full`) mutating; `toggle-pause` (optional `paused` bool / `toggle` bool default true; per-view `paused` default false, freezes live sampler and manual ticks, explicit refresh still one-shot, restore default false) mutating; `filter` (`value` required string <=128 bytes, no NUL/control, empty clears) mutating; `clear-filter` (no fields, no-op `changed:false`/`no_mutation:true` when already empty) mutating; `move` (`delta` int, `index`/`row` non-negative int, `row_id` string, optional `to:"top"|"bottom"`; unknown explicit row id -> `row_not_found`) mutating; `select` (`row`/`index` non-negative int or `row_id` string) mutating; `scroll` (`y` non-negative int or `dy`/`delta` int) mutating; `refresh` (no fields) read-only, **no `base_seq`** sent, `seq` unchanged, response `action:"refresh"` with sample/sampled_at/revision/view; `tick` (no fields, test-only manual clock; service returns `invalid_request` without `--proc-manual-tick`) read-only, **no `base_seq`** sent, `seq` unchanged; `close` (no fields) mutating, destroys the singleton view and stops its sampler. All mutating actions send tracked `base_seq` and `seq++` on change; CLI rejects unknown/extra fields (including any `cmdline`/`environ`/action field) with `cli_invalid_command` and never echoes values or process secrets; response view `processes` exposes `show_per_cpu`/`show_mem_lines` (default true), `command_mode` (default `"full"`), and bounded/redacted `rows[].cmdline`/`cmdline_truncated`; raw cmdlines/environ values are never echoed, and no signal/kill/action ops are exposed (todo 063 owner-gated) |
| `subscribe` | optional `since_seq` | op `subscribe`; returns the response line only (this line-oriented CLI does not emit subscription events) |
| `lifecycle` | optional `action` (`status` default, `quit`) | op `lifecycle`: command-role only; `status` returns `lifecycle:"running"` plus context/role/subscriber/watch/restore/adapter diagnostics and never bumps `seq`; `quit` returns `lifecycle:"quitting",quitting:true` and stops the CLI after the response while the service shuts down/cleans up; no `base_seq` is sent; non-command roles receive `capability_denied` pass-through with no mutation |
| `restore-save` | — | op `restore-save`: command-role-only atomic restore file write (`--restore-file PATH` service); returns `restore_file`/`schema`/`version`/`bytes`/`buffers`/`views` (or `restore_unconfigured`/`restore_write_failed`) without bumping `seq`; no `base_seq` is sent and read-only/edit roles receive `capability_denied`; existing `raw` passthrough still works |
| `quit` | optional `base_seq` | apply `["command","quit"]` (editor quit flag), then close/detach the session (socket mode leaves the context service alive) |
| `raw` | `request:{...}`, optional `track:true` | send a raw protocol v1 request as-is (for example any op not covered above); does not advance the agent's tracked seq unless `track:true` |

Semantic commands validate JSON shape/required fields at the CLI
(`cli_invalid_command` on bad types/missing `open-file.path`/`code-*.text`/
`focus` target), and leave protocol enum/path/role validation to the service, so
service error codes (`invalid_request`, `invalid_path`,
`already_exists`, `not_empty`, `capability_denied`, `session_not_found`,
`attention_not_found`, etc.) pass through unchanged. The newer semantic
commands (`save-all`, `close-buffer`, `view-range`, `view-point`, `goto-home`,
`goto-definition`, `code-session`, `code-row`, `code-config`, `lifecycle`,
`restore-save`) reject unknown fields at the CLI; `view-range` validates
non-negative `start_line`/positive `count`, `view-point` validates required
`line` and optional `col` as non-negative integers up to 1073741824, `code-row`
validates `action_index` as a non-negative integer only with `activate`, and
`code-session`/`code-config` accept documented alias spellings only when they
agree (conflicting aliases fail cleanly without echoing values). `tab`/`pane`/
`code-mounts` also reject unknown fields and validate `tab.tab_index` as a
non-negative integer, `pane.split`/`edge`/`orientation` as strings, `pane.ratio`
and `pane.delta` as finite numbers, and `code-mounts.work` as a string. Editing
commands also reject unknown fields and require a non-empty string for
`yank-text.text` / `region-edit.action`; the semantic edit-key commands accept
only `op`/`id`/`base_seq`; the editops commands additionally validate allowed
widths (`1..16`, plus `tab`/`tabs` only for indent), comment actions, booleans,
and the required non-empty <=1024-byte line-filter pattern at the CLI. Service
`event_failed` invalid-regex responses are rewritten with a generic
`invalid regex pattern` error so the pattern is never echoed, while preserving
`code`, `seq`, and the rest of the response. Shell errors, clipboard payloads,
CLI validation errors, and profile config values are never echoed into CLI
error text or stderr; CLI errors never echo command field values, paths,
secrets, or capability tokens.

### `base_seq`, conflicts, and audit

Every mutation (`open`, `type`, `key`, `edit`, `search`, `save`, `save-as`,
`save-all`, `revert-buffer`, `close-buffer`, `goto-home`, `goto-definition`,
`mark`/editing commands, semantic edit-key commands, all semantic editops
commands, `shell-run`, `shell-interrupt`, `quit`) and every semantic
precondition op (`open-file`, `open-dir`, `dir`, `focus`, `tab`, `pane`,
`history`, `view-scroll`, `attention`, `code-prompt`, `code-steer`,
`code-interrupt`, `code-permission`, `code-question`, `code-session`,
`code-row`, `code-config` `agent`/`model`, `shell-error`, `top`, and mutating
`processes` actions (`sort`, `filter`, `clear-filter`, `move`, `select`,
`scroll`, `close`)) sends `base_seq`: the
command's explicit `base_seq` when supplied, otherwise the last successful
snapshot `seq` tracked by the CLI. Read-only semantic ops (`view-range`,
`view-point`, `code-config` `list`/`status`, `code-mounts`, `workspace-search`,
`man`, `subscribe`, `processes` `refresh`/`tick`), lifecycle (`lifecycle` status/quit), and command-role
`restore-save` send no `base_seq` (and never treat a supplied one as a
precondition), so they leave `seq`/state/files untouched even when the CLI's
tracked seq is stale. Failed/conflict responses do not advance the tracked seq,
so an agent that did not re-read keeps colliding until it issues
`view`/`state`/`seq` (or intentionally retries with an explicit
`base_seq: current_seq`). `raw` is a passthrough for another actor/debugging
and does not advance the agent seq unless `track:true`.

All CLI-added requests carry `source` and `actor` audit metadata (default
`source:"agent"`, `actor:"agent:<session>"`). The service keeps audit separate
from canonical state/frame/view; responses echo it under `audit`.

A stale `base_seq` returns the service's structured `conflict` response
unchanged (`ok:false`, `code:"conflict"`, `base_seq`, `current_seq`, current
`state`/`frame`/`view`, `seq`) and changes nothing (no core mutation, no seq
bump, no workspace write).

### Output and exit codes

Each input line yields exactly one output JSON line:

- service-backed commands: the exact protocol v1 `type:"response"` object
  (`v`, `type`, `id`, `ok`, `seq`, `view`/`state`/`frame`, `audit`, error fields);
- CLI-level failures: `{"v":1,"type":"cli_error","id":...,"ok":false,"code":
  "cli_...","error":"...","seq":<lastSeq>}` with codes `cli_invalid_json`,
  `cli_invalid_command`, `cli_unknown_op`, `cli_transport`, `cli_timeout`.

Scripts continue after a rejected command so an agent can re-read and retry in
the same session. Exit status: `0` all commands ok; `2` usage/startup (including
hello failure); `3` a service rejected a command (e.g. `conflict`,
`event_failed`; the script may still have recovered later); `4` a CLI command
error; `5` transport/session failure.

### Restore / service restart from the agent socket

The CLI does not own context persistence or restart the service in socket mode.
With an M3-T5 `--restore-file PATH` service, a command-role agent can send the
semantic `{"op":"restore-save"}` (or the equivalent `raw` request; atomically
writes the restore file, no `seq` bump), then the service can be stopped/restarted with the same
`--restore-file` + `--opencode-fixture`/`--opencode-url`. A new socket
connection (new token if auto-generated) reattaches to the restored editable
buffers/layout and `restore-save` remains command-role-only; `edit` agents can
immediately steer restored Code sessions and open/edit/search/save files while
Code reattach proceeds asynchronously. See `logic-go/PROTOCOL.md` M3-T5 section
and `logic-go/restore-check.mjs`.

## Edit keys and commands

Agents can use the raw key events (`key` with `"A-d"`, `"A-Delete"`,
`"A-Backspace"`, `"A-BS"`, `"A-c"`, `"A-l"`, `"A-u"`, `"A-t"`, `"C-x t"`,
`"A-="`, `"C-A-a"`, `"C-A-e"`), the matching `["command", ...]` events through
`edit`, or the semantic commands above. `delete-next-word`/`delete-previous-word`
return the same bounded `clipboard:{action:"delete-word",text,bytes}` object
as `cut`/`cut-line` (the text is also the newest kill-ring entry for
`yank`/`yank-roll`), while `count-region` is non-mutating and returns the
`view.echo` count. Read-only roles and non-editable (Dir/Code) focus reject
these commands with `capability_denied`/`read_only_view` and no `seq` bump.
UTF-8 byte offsets are preserved, edits are single-step undo/redo, and
`count-region` characters are Unicode runes (words are token runs).

## Proof

Run:

```sh
node agent-cli/demo.mjs
```

It spawns the real CLI against a temp workspace and checks:

1. **Headless edit/search/save** — open `a.txt`, `key "A->"`, `type "beta\n"`,
   `search "beta"`, `key "Enter"`, `save`, `view`, `state`; workspace bytes
   `alpha\nbeta\n`; `state`/`frame` pass `contracts/trich-contract.mjs
   check`; audit `source:"agent"`, `actor:"agent:ses_m3t2_demo"`; EOF exits 0.
2. **Stale conflict after simulated window edit** — the agent opens/views at
   `seq 1`; `raw` injects a `source:"window"`, `actor:"window"` `apply` typing
   `WINDOW` at `base_seq 1` (`seq 2`, unsaved); the agent's `type "AGENT"` with
   `base_seq 1` is rejected with `conflict` (`current_seq:2`, full snapshot,
   snapshot equals canonical `state` at seq 2, no workspace write); auto
   `base_seq` still conflicts until `state` re-read; retry succeeds (`seq 3`),
   save succeeds (`seq 4`). Then a second window edit (`seq 5`) followed by a
   stale `save base_seq 4` conflicts without writing the workspace; re-read and
   retry save succeeds (`seq 6`). `quit` succeeds (`seq 7`) and closes the
   session; exit 3 because the script included deliberate conflicts.
3. **CLI errors** — unknown op, missing field, and malformed JSON each return
   `type:"cli_error"` with exit `4`.
4. **Env + --bin audit** — a session spawned with `TRICH_AGENT_SESSION` /
   `TRICH_AGENT_SOURCE` and `--bin .build/trich-service` reports
   `audit.source:"agent-env"`, `audit.actor:"agent:ses_from_env"` and exits 0.

The script prints a transcript of commands (`>`) and responses (`<`) and pass
timings; temp workspaces are removed afterwards.

### Actual transcript excerpt

```text
$ node agent-cli/demo.mjs

=== headless edit/search/save (EOF closes service, exit 0) ===
> {"op":"hello"}
< {"v":1,"type":"response","id":"hello","seq":0,"ok":true,"protocol":"trich-context","protocol_version":1,"context":{"id":"ctx-m3t2","role":"edit"},"capabilities":["hello","state","frame","view","open","apply","save","subscribe","base_seq","audit","seq","typed-envelope"],"reserved_ops":["resize","set-point","scroll","attach","detach","lifecycle","quit","propose"],"subscribe_queue_bound":4,"legacy_v0":{"flag":"--protocol-version 0","note":"M2-T0 legacy JSONL op requests; default for --protocol stdio"},"audit":{"source":"agent","actor":"agent:ses_m3t2_demo"}}
> {"op":"open","path":"a.txt","base_seq":0}
< {"v":1,"type":"response","id":"c1","seq":1,"ok":true,"view":{"seq":1,"buffer":{"name":"a.txt","modified":false,"text":"alpha\n",...},...},"audit":{"source":"agent","actor":"agent:ses_m3t2_demo"}}
> {"op":"key","keys":"A->"}
< {"v":1,"type":"response","id":"c2","seq":2,"ok":true,"view":{"seq":2,"point":{"offset":6,"line":1,"col":0},...},"audit":{"source":"agent","actor":"agent:ses_m3t2_demo"}}
> {"op":"type","text":"beta\n"}
< {"v":1,"type":"response","id":"c3","seq":3,"ok":true,"view":{"seq":3,"buffer":{"name":"a.txt","modified":true,"text":"alpha\nbeta\n",...},...},"audit":{"source":"agent","actor":"agent:ses_m3t2_demo"}}
> {"op":"search","text":"beta"}
< {"v":1,"type":"response","id":"c5","seq":5,"ok":true,"view":{"seq":5,"prompt":{"active":true,"kind":"search","text":"beta"},"point":{"offset":10,"line":1,"col":4},...},"audit":{"source":"agent","actor":"agent:ses_m3t2_demo"}}
> {"op":"key","keys":"Enter"}
< {"v":1,"type":"response","id":"c6","seq":6,"ok":true,"view":{"seq":6,"prompt":{"active":false,"kind":"minibuffer","text":""},"point":{"offset":10,"line":1,"col":4},...},"audit":{"source":"agent","actor":"agent:ses_m3t2_demo"}}
> {"op":"save"}
< {"v":1,"type":"response","id":"c7","seq":7,"ok":true,"view":{"seq":7,"buffer":{"name":"a.txt","modified":false,"text":"alpha\nbeta\n",...},"echo":"Saved",...},"audit":{"source":"agent","actor":"agent:ses_m3t2_demo"}}
> {"op":"view"}
< {"v":1,"type":"response","id":"c8","seq":7,"ok":true,"view":{"seq":7,...},"audit":{"source":"agent","actor":"agent:ses_m3t2_demo"}}
> {"op":"state"}
< {"v":1,"type":"response","id":"c9","seq":7,"ok":true,"state":"(state ...)","frame":"(frame ...)","view":{"seq":7,...},"audit":{"source":"agent","actor":"agent:ses_m3t2_demo"}}
state/frame contract check: PASS

=== conflict/re-read/retry (raw = simulated window client, exit 3) ===
> {"op":"open","path":"a.txt","base_seq":0}
< {"v":1,"type":"response","id":"c1","seq":1,"ok":true,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"view"}
< {"v":1,"type":"response","id":"c2","seq":1,"ok":true,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"raw","request":{"op":"apply","event":["type","WINDOW"],"base_seq":1,"source":"window","actor":"window"}}
< {"v":1,"type":"response","id":"c3","seq":2,"ok":true,...,"audit":{"source":"window","actor":"window"}}
> {"op":"type","text":"AGENT","base_seq":1}
< {"v":1,"type":"response","id":"c4","seq":2,"ok":false,"code":"conflict","error":"base_seq 1 is stale; current seq is 2","base_seq":1,"current_seq":2,"state":"(state ...)","frame":"(frame ...)","view":{"seq":2,"buffer":{"text":"WINDOWalpha\n",...}},"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"type","text":"AGENT"}
< {"v":1,"type":"response","id":"c5","seq":2,"ok":false,"code":"conflict","error":"base_seq 1 is stale; current seq is 2","base_seq":1,"current_seq":2,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"state"}
< {"v":1,"type":"response","id":"c6","seq":2,"ok":true,"state":"(state ...)","frame":"(frame ...)","view":{"seq":2,"buffer":{"text":"WINDOWalpha\n",...}},"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"type","text":"-AGENT"}
< {"v":1,"type":"response","id":"c7","seq":3,"ok":true,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"save"}
< {"v":1,"type":"response","id":"c8","seq":4,"ok":true,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"view"}
< {"v":1,"type":"response","id":"c9","seq":4,"ok":true,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"raw","request":{"op":"apply","event":["type","+WIN2"],"base_seq":4,"source":"window","actor":"window"}}
< {"v":1,"type":"response","id":"c10","seq":5,"ok":true,...,"audit":{"source":"window","actor":"window"}}
> {"op":"save","base_seq":4}
< {"v":1,"type":"response","id":"c11","seq":5,"ok":false,"code":"conflict","error":"base_seq 4 is stale; current seq is 5","base_seq":4,"current_seq":5,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"state"}
< {"v":1,"type":"response","id":"c12","seq":5,"ok":true,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"save"}
< {"v":1,"type":"response","id":"c13","seq":6,"ok":true,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
> {"op":"quit"}
< {"v":1,"type":"response","id":"c14","seq":7,"ok":true,...,"audit":{"source":"agent","actor":"agent:ses_m3t2_conflict"}}
rejected mutations wrote nothing; workspace final bytes verified

agent-cli demo: PASS
timing: headless=94ms conflict=53ms cli-errors=40ms env-bin=45ms
```

(`...` elides long repeated `state`/`frame`/`rows` fields in this excerpt; the
demo script prints the full JSON lines and asserts on them. The concrete run
above measured 94ms headless, 53ms conflict/retry, 40ms CLI errors, 45ms env/bin.)

## Semantic command proof (M6-T9 / M6-T19)

```sh
node agent-cli/semantic-demo.mjs
```

It runs ten temp-workspace CLI sessions against the real headless stdio
service (plus the todo 073 fixture-procfs visibility sessions) and checks:

1. **Semantic success (exit 0, fixture service)** — original `open`/`key`/
   `type`/`search`/`save` still work; `open-file` creates/lines/cols/splits;
   `open-dir` + `dir` filter/sort/mark/toggle/refresh/clear-marks/select/move/
   enter/up/back/reveal/create/mkdir/rename/copy/recursive/delete mutate the
   workspace as expected; `pane`/`tab`/`history`/`view-scroll`/`focus` move
   layout/focus/scroll; `attention` list (non-mutating)/next/prev/focus with
   `attention_id`; `code-prompt`/`code-steer`/`code-interrupt`/
   `code-permission`/`code-question` update the fixture sessions/attention;
   `raw` still passes a protocol request as-is; `subscribe` returns a
   subscriber; final `state`/`frame` pass `contracts/trich-contract.mjs`.
2. **Errors, conflict, `code-session` create (exit 4 for deliberate CLI
   errors)** — CLI field/type errors return `cli_invalid_command` without
   seq/workspace changes; service errors (`invalid_request`, `already_exists`,
   `invalid_path`, `not_empty`, `attention_not_found`, `session_not_found`,
   `question_not_found`, `view_not_found`) leave seq/workspace unchanged; a
   raw `source:"window"` edit makes semantic `dir`/`open-file` auto `base_seq`
   conflict with full snapshot and no `stale.txt` write, then `state` re-read
   and retry succeed; `code-session` `action:"create"` succeeds on the fixture
   adapter (`fake-opencode`) with `session_id`, `title`, `agent`, `created`,
   focused view and `seq++`.
3. **Code row navigation/activation (exit 4 for deliberate CLI errors)** — on
   the fixture service, `code-row` default `move`, `delta`/`index` clamps,
   `select` by `row_id`/`index`, and `activate` of the fixture tool row
   (`part:call_1`) opens `parser.go` at exact line 3/col 1 (0-based line 2);
   permission/question rows activate with focus fallback and no adapter reply;
   `status` activate returns `no_row_action` without mutation; service errors
   (`row_not_found`, `session_not_found`, `view_not_found`, `invalid_request`)
   and CLI type errors (`cli_invalid_command`) leave seq unchanged; selection/
   move leaves canonical `.state`/`.frame` unchanged; a raw window edit makes
   automatic `base_seq` conflict (no mutation/workspace write), then `view`
   re-read and `code-row` retry succeed.
4. **Layout duplicate tabs and pane lifecycle (exit 4 for deliberate CLI
   errors)** — duplicate tabs via `tab` `add`/`next`/`prev` plus explicit
   `tab_index` select/close, out-of-range `tab_index` `invalid_request`,
   last-tab close to hidden-bar/tabless live tab and reopen in place; `pane`
   `split` duplicates the active view across
   panes, `resize` ratio/no-op/delta/edge plus `split_not_found`/
   `pane_not_found`/`invalid_request`, `max` collapses other panes, `close`
   removes a split pane and rejects sole pane `last_pane`/unknown pane; CLI
   field-type errors (`tab_index`, `ratio`, `delta`, `split`, `edge`, unknown
   fields) fail `cli_invalid_command` with seq unchanged and workspace files
   untouched.
5. **Dir bulk marks (exit 4 for deliberate CLI errors)** — `dir`
   `copy-marks`/`delete-marks` empty-mark rejection, directory
   `recursive:true` requirement (prevalidated no partial copies), missing
   destination `not_found`, recursive copy preserving source marks,
   destination conflict `already_exists` with no partial copy, CLI type errors,
   stale `base_seq` conflicts on both bulk ops with no files changed, `state`
   re-read/retry, recursive directory delete-marks, and non-recursive non-empty
   directory `not_empty` with no mutation.
6. **Code mounts (exit 4 for deliberate CLI errors; read-only exit 3/0)** —
   `code-mounts` against the `--opencode-mounts-fixture` returns the service
   `work`/`candidates`/`defaults` unchanged with no `base_seq`/`seq`/state/file
   changes, resolves optional `work`, rejects escaping/missing `work` as
   `invalid_request` without path echo, CLI type/unknown-field validation,
   read-only allowed fixture success, and (with an isolated binary so helper
   discovery cannot mask it) structured `supervisor_unavailable` pass-through
   for read-only with seq 0.
7. **Read-only role (exit 3)** — `open-dir`, `dir` (including bulk mark
   denials), `open-file`, `code-prompt`, `code-row` move/select/activate,
   `attention`, `save`, `focus`, `bury`, `tab`, `pane`
   split/resize/close/max all return `capability_denied` with seq 0 and no
   files created.
8. **top/processes fixture procfs success (exit 0)** — `--proc-root` fixture
   `basic`, `--proc-tick-ms 1000`, `--proc-manual-tick`: `hello` grants
   `processes` for host stdio; `top` creates singleton `view-0` with exact
   fixture summary/columns/rows (`1:100` init, `1001:500` proc one,
   `1002:600` worker), bounded window/overscan and SurfaceView mirror; `top`
   current/split reuses the record; `sort` comm asc/toggle and pid asc,
   `filter`/`clear-filter`/no-op, `move`/`select` by row/index/delta/row_id/to,
   `scroll` clamp, `refresh`/`tick` keep `seq` with manual sample/sampled_at
   clock, canonical `state`/`frame` never contain process data, `close`
   destroys the view, workspace untouched, and no environ/cmdline secret or
   raw `cmdline`/environ secret value appears (bounded redacted `cmdline` and `[redacted]` are expected under todo 120).
9. **top/processes CLI/service errors and stale conflict (exit 4)** — unknown
   action (no 063 actions), missing/unknown/extra fields (including
   `cmdline`/`environ`) and wrong types return `cli_invalid_command` without
   echo or mutation; service `invalid_request`/`row_not_found`/
   `view_not_found`/`processes_required` pass through with `no_mutation`;
   read-only `refresh`/`tick` ignore a stale supplied `base_seq` while a raw
   window `top` mutation makes the next mutating `sort` conflict with no
   mutation, then `view` re-read/retry succeeds.
10. **top/processes visibility (exit 3)** — `read-only` role gets
    `capability_denied` (role/op) for `top`, `processes` sort and `refresh`
    with `processes_access.granted:false`, no negotiated processes capability
    and no view created; `--processes-access off` denies `top`/`processes` with
    `capability:"processes"`, `mode:"off"`, `no_mutation:true`, seq 0 and no
    sampler/view.

Excerpt from the semantic success transcript (slimmed; the demo asserts full
responses):

```text
=== semantic commands success (fixture Code, Dir, layout, raw) ===
> {"op":"hello"}
< {"v":1,"type":"response","id":"hello","ok":true,"seq":24}
> {"op":"open-file","path":"sub/split.txt","create":true,"open_in":"split","orientation":"horizontal"}
< {"v":1,"type":"response","id":"c10","ok":true,"seq":34,"path":"sub/split.txt","view_id":"view-5","created":true}
> {"op":"open-dir","path":"."}
< {"v":1,"type":"response","id":"c11","ok":true,"seq":35,"path":".","view_id":"view-6"}
> {"op":"dir","action":"mark","path":"a.txt"}
< {"v":1,"type":"response","id":"c16","ok":true,"seq":40,"action":"mark","path":".","target":"a.txt","view_id":"view-6","marks":["a.txt"]}
> {"op":"attention","action":"focus","attention_id":"question:form_1"}
< {"v":1,"type":"response","id":"c62","ok":true,"seq":84,"action":"focus","view_id":"view-0","focus":"view-0","total":2,"index":1}
> {"op":"code-prompt","session":"ses_main","text":"Run semantic prompt"}
< {"v":1,"type":"response","id":"c64","ok":true,"seq":86,"action":"session.prompt","view_id":"view-0","delivery":"queue"}
state/frame contract check: PASS
agent-cli semantic demo: PASS
```

Semantic commands use the same `ContextSession` request path in stdio and
socket modes, so they work over `--socket`/`--role` with identical role,
conflict, and JSON behavior. The fixture/`--dir-watch-interval`/
`--profile-config`/opencode/`--proc-root`/`--proc-tick-ms`/`--proc-manual-tick`/
`--processes-access` options above are stdio-only service launch pass-throughs.

### Editing, clipboard, save-as, shell, and profile proof

```sh
node agent-cli/feature-demo.mjs
```

It drives the real stdio service (and a real socket service for the shared
semantic path) through:

- `mark`/`copy`/`cut`/`cut-line`/`paste`/`yank`/`yank-roll`/`yank-text` (plus
  aliases and `region-edit`) with exact buffer/mark/point assertions and
  bounded `clipboard:{action,text,bytes}` payloads; copy/cut leave text as the
  service returned it, while CLI errors/stderr never echo clipboard text;
- `save-as` (new path, overwrite refusal, overwrite success) and `revert-buffer`
  (external disk change, `changed`/`discarded_modified`);
- `shell-run` with explicit command, `command_source` line/region/code,
  output-view completion, `shell-interrupt`, invalid/blank/out-of-range errors,
  and no command/token leakage in CLI error lines or stderr;
- `--profile-config` stdio pass-through (configured root allows bounded Dir
  `up`, malformed config is rejected without echoing profile option values,
  and `--socket`/`--runtime` conflict is a usage error);
- strict CLI validation for the new editing commands, read-only role denials,
  and a socket-mode `--runtime` session using the new commands.

```text
feature-demo: PASS editing/clipboard mark/copy/cut/paste/yank/yank-roll/yank-text, save-as/revert (exit 4 for CLI errors)
feature-demo: PASS shell-run command_source line/region/code, rerun, shell-interrupt, errors without command leakage
feature-demo: PASS read-only denials for editing and shell commands
feature-demo: PASS --profile-config stdio pass-through, root bounds, safe errors and option conflicts
feature-demo: PASS socket --runtime editing/clipboard, shell command_source, read-only denial and quit cleanup

agent-cli feature demo: PASS
```

### Indentation/comment/whitespace editops proof

```sh
node agent-cli/editops-demo.mjs
```

It drives the real stdio service plus a real `--runtime` socket service through:

- `indent-line`/`indent-region`/`indent-buffer`, `unindent-*`,
  `indent-rigidly` (`count`), `untabify`, `comment-region` (all actions),
  `uncomment-region`/`uncomment`, `toggle-comment-region`/`toggle-comment`,
  `flush-trailing-whitespace` (with `buffer`/`all` and aliases), literal/regex
  `flush-lines`/`keep-lines` and `-regex` aliases, and `trim`;
- mark-region indent/unindent round trips with the mark preserved, CRLF and
  mixed-tab byte-exact save, and single-step undo/redo byte restoration;
- strict CLI validation for unknown fields, widths/types/ranges, comment
  actions, booleans, missing/empty/NUL/oversize patterns, and generic redacted
  regex service errors with no input or pattern text in output/stderr;
- stale `base_seq` conflict with no write, re-read/retry success, and
  source/actor audit pass-through; read-only role denials; and a socket
  `--runtime` edit/save/audit/quit-cleanup session with token non-leak.

```text
editops-demo: PASS indent/comment/whitespace/filter commands, region mark, byte-exact save/undo/redo
editops-demo: PASS strict CLI validation, redacted regex errors and no input/pattern leakage
editops-demo: PASS stale base_seq conflict/re-read/retry and source/actor audit pass-through
editops-demo: PASS read-only denials for all semantic editops
editops-demo: PASS socket --runtime editops edit/save, audit, token non-leak and quit cleanup

agent-cli editops demo: PASS
```

### Symbol navigation proof

```sh
node agent-cli/symbols-demo.mjs
```

It drives the real stdio service with `--profile-config` on a temp
gvmd+gvm-libs fixture through:

- `symbol-at-point` at `src/main.c:4:3` returning `word:"foo"`,
  `position`/`occurrence`, ranked cross-root candidates
  (`../gvm-libs/src/foo.c`, `../gvm-libs/include/gvm/base/foo.h`) with
  `root_id`/`root_path`/`root_rel_path`/provider/confidence/rank, provider
  order `lsp,index,tags,fallback`, limits and revisions;
- `definition` pure queries for `foo`/duplicate `dup_fn`, ambiguous open
  (`status:"ambiguous"`, `opened:false`, `selected:null`, no seq bump),
  unknown `candidate_id`, `open:true` with `candidate_id` opening the
  cross-root duplicate, and gvm-libs origin resolving `gvmd_callback` into
  gvmd;
- `references` reference-only and `include_declaration:true` structured
  counts/files_scanned/bytes_scanned;
- `workspace-symbol` kind array/root/scope/limit/truncation, query non-echo,
  secret query empty result, position-field/type/unknown-field CLI
  validation, `symbol-cancel` all/unknown, read-only `capability_denied`
  for every symbol op, and no absolute path/secret/token leakage.

```text
agent-cli symbols demo: PASS symbol-at-point/definition/references/workspace-symbol/cancel/role
```

### Newer-ops parity proof

```sh
node agent-cli/parity-demo.mjs
```

It drives the real fixture-backed stdio service plus a command-role socket
runtime (`--restore-file`) through:

- `code-config` list/status/agent/model, `item`/`catalog`, `provider_id`/
  `providerID`, `adapter_id` normalization, empty-variant clear, alias-conflict
  and type CLI errors, read-only role denial, stale `base_seq` conflict only on
  mutating actions (list/status succeed while stale because no `base_seq` is
  sent), and no value/secret leakage;
- `code-session` create with model/provider/variant aliases, attach with
  `session`/`session_id` and `adapter`/`adapter_id` aliases, idempotent
  `created:false` attach, model/variant structured errors, alias-conflict/type
  CLI errors, and stale `base_seq` conflict/re-read/retry;
- `code-row` `action_index` activate (`open-file` and explicit `focus` action),
  out-of-range/non-activatable structured errors, negative/non-integer/
  non-`activate` CLI validation, `no_mutation`/seq stability, and stale
  conflict/re-read/retry;
- `save-all` two-buffer save, zero-dirty `noop` without seq bump,
  `file_changed_on_disk` failure then `overwrite:true`, CLI validation, and
  stale `base_seq` conflict/re-read/retry; `close-buffer` by `path`/`dir`/
  `view`, `unsupported_view_kind`/`view_not_found` with `no_mutation:true`,
  CLI validation, and stale conflict;
- read-only `view-range`/`view-point` range/tab/EOF/`read_only_view` behavior,
  CLI range/line/col/unknown-field validation, and seq/state stability;
- `goto-definition` success/missing-tag/no-word/invalid-tag-path/non-editable
  structured errors without outside-path/content leakage, CLI validation, and
  stale conflict/re-read/retry; `goto-home` opens the ordinary absolute HOME
  Dir path (HOME-shortened `~` title) with canonical listing state;
  path non-leak, CLI validation, and symlink rejection;
- read-only allowed `view-range`/`view-point` and denied mutating/code-role
  ops; edit-role `lifecycle`/`restore-save` denials keeping the service alive;
  command-role stale-seq `lifecycle status`, `restore-save` (`0600` file, no
  `seq` bump), and `lifecycle action:"quit"` cleanup with token/path non-leak;
- `processes` stdio against the `tricky` fixture procfs: `top` fixture
  scan/comm/fallback rows, `sort`/`filter`/`clear-filter`/`move`/`select`/
  `scroll`/`close`/`processes_required`, `refresh`/`tick` with no `base_seq`
  (stale supplied seq ignored), stale mutating `sort` conflict/re-read/retry,
  CLI invalid-field (`cmdline`/`environ`/unknown action) `cli_invalid_command`
  and no environ/raw-cmdline/secret echo;
- `processes` socket default host-mode with an agent/container client using
  only runtime token/socket (no `host_token`): `hello` reports
  `processes_access:{mode:"host",granted:false}`, `top`/`processes` return
  `capability_denied` (`capability:"processes"`, `mode:"host"`,
  `no_mutation:true`) with seq 0, `view` has no processes view/process data,
  CLI validation leaks nothing, and command-role `lifecycle action:"quit"`
  cleans up socket/token/`host-token` without leaking secrets.

## Socket mode (M3-T3)

- `context-session.mjs` isolates the transport: with `--socket` it connects a
  Node `net.Socket` to the existing Unix socket and uses the exact same JSONL
  v1 envelope, request-id matching, `request()`/`close()` API, `base_seq`
  tracking, audit metadata, conflict handling, and exit codes. EOF/close sends
  a FIN/detach and does not stop the context service.
- `--runtime DIR` (alias `--runtime-dir`, env `TRICH_AGENT_RUNTIME`) is the
  launcher-runtime shortcut: it validates the runtime directory, resolves
  `DIR/context.sock` (existing Unix socket owned by the current user) and
  `DIR/token`, then behaves exactly like `--socket DIR/context.sock
  --token-file DIR/token`. This matches the layout created by
  `bin/trich --runtime DIR` (`context.sock`, `token`,
  `service.pid`, `service.argv`, `service.log`); the CLI only reads the socket
  and token and never touches the service metadata or stops the context.
- The CLI reads the token from `--token-file`, `--token-env VAR`, or
  `TRICH_AGENT_TOKEN`, never prints it, and adds `"token"` to `hello`. Token
  files are checked with lstat as regular files (no symlinks), owned by the
  current user, with no group/other permission bits (0600). Socket
  `hello` defaults to `role:"edit"` unless `--role` overrides it; the service
  enforces the role ceiling server-side. Wrong/missing token fails `hello`
  (exit `2`, service stays alive); denied ops return `capability_denied` with
  no mutation/seq change (exit `3`). For context shutdown use a command-role
  `raw` request `{"op":"quit"}` or `{"op":"lifecycle","action":"quit"}`.
- Over stdio there is one service stream, so `demo.mjs` uses the `raw` command
  with `source:"window"` to interleave a simulated window edit between the
  agent's read and retry. Over the socket the window/host is a separate client
  connection sending its own requests/events to the same serialized context;
  the agent's stale `base_seq` conflict behaves identically.

### Socket proof

```sh
node agent-cli/socket-demo.mjs
```

The script starts the Go service with `--service socket --role command`, then
checks:

1. Headless agent CLI over the socket (`--role edit`): open `a.txt`, `key
   "A->"`, `type "beta\n"`, `search "beta"`, `key "Enter"`, `save`, `view`,
   `state`; workspace bytes `alpha\nbeta\n`; `state`/`frame` contract check;
   audit `source:"agent"`, `actor:"agent:ses_m3t3_socket"`; token absent from
   output; exit 0.
2. Wrong token file: `hello` returns `auth_failed` with no view/state, CLI
   exits 2; service stays alive.
3. Role enforcement: read-only cannot `open`/`save`/`apply`/`lifecycle`/`quit`;
   edit cannot `lifecycle`/`quit` or `inject shell`; all return
   `capability_denied` and leave `seq 7`/workspace unchanged.
4. Conflict over separate connections: an interactive edit-role agent CLI
   holds a snapshot while a separate raw socket "window" client applies an edit
   with `source:"window"` and subscribes to its update; the agent's next
   mutation (auto `base_seq`) gets structured `conflict` with current snapshot
   and writes nothing, re-read/retry succeeds, a later stale `save` conflicts
   without writing, re-read/save succeeds; CLI exits 3 for the deliberate
   conflicts.
5. Command role `lifecycle status` + explicit quit: response `quitting:true`,
   service exits 0, socket and auto-generated token removed, token not in
   service/CLI logs.

Measured in this container (clean run, `socket-demo.mjs`): service start to
socket ~4–13 ms, headless socket CLI edit/search/save ~84–107 ms, conflict
scenario ~124–146 ms. (Service attach from the Wayland host is measured
separately in `host-wayland/README.md`.)

### Runtime-dir proof

```sh
node agent-cli/runtime-demo.mjs
```

It starts a temp headless socket service with `--service socket --runtime-dir
DIR` (creating `DIR/context.sock` and `DIR/token`, both 0600), then checks:
`--runtime DIR` edit/search/save with `TRICH_AGENT_*` unset (contract check,
seq 7, workspace bytes written); `--runtime-dir` alias and `TRICH_AGENT_RUNTIME`
env; wrong token rejected (`auth_failed`, exit 2, service alive); token mode
0644, token symlink, missing token/socket/runtime usage errors (exit 2, token
never printed); conflicting `--socket`/`--token-file`/`--token-env`/
`TRICH_AGENT_TOKEN`/`TRICH_AGENT_*` combinations rejected with exit 2
and secret values absent from all output; command-role `lifecycle status` +
explicit `quit` exits 0 and cleans socket/token. Temp dir and service process
are cleaned up in `finally`.
