#!/usr/bin/env node

// Tiny stdlib-only agent consumer CLI for the M3-T1/M3-T3 context service
// protocol v1 over stdio or an existing per-context Unix socket. Reads JSON
// commands (JSONL) from stdin or a script file and writes one JSON response per
// command (exact service response, or a type:"cli_error" object for CLI-level
// failures).

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import Readline from 'node:readline'
import Url from 'node:url'

import { ContextSession } from './context-session.mjs'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const defaultBin = Path.resolve(scriptDir, '..', 'logic-go', 'trich-service')

const USAGE = `usage: agent-cli.mjs [options] [script.jsonl | -]

Speaks trich-context protocol v1 over stdio to logic-go/trich-service, or
connects to an existing per-context Unix socket with --socket or a live
trich runtime directory with --runtime. Reads one JSON command per line
(stdin by default) and writes one JSON response per line on stdout. EOF closes
the session (exit 0); in socket/runtime mode it detaches without stopping the
context service. The "quit" command applies the headless quit event and closes
the session.

options:
  --bin PATH              trich-service (or wrapper) path [env: TRICH_AGENT_BIN]
  --runtime DIR           connect via a trich runtime layout:
                          DIR/context.sock + DIR/token (alias: --runtime-dir)
                          [env: TRICH_AGENT_RUNTIME]
  --socket PATH           connect to an existing Unix socket instead of stdio
                          [env: TRICH_AGENT_SOCKET]
  --token-file PATH       capability token file for --socket (0600)
                          [env: TRICH_AGENT_TOKEN_FILE]
  --token-env VAR         read capability token from environment variable VAR
                          [env: TRICH_AGENT_TOKEN_ENV]
  --session ID            audit session id; actor defaults to agent:<ID>
                          [env: TRICH_AGENT_SESSION]
  --actor VALUE           explicit audit actor [env: TRICH_AGENT_ACTOR]
  --source VALUE          audit source (default: agent)
                          [env: TRICH_AGENT_SOURCE]
  --context-id ID         service --context-id (stdio mode)
  --role ROLE             hello/service role: read-only | edit | command
                          (default edit; stdio also passes --role to service)
  --subscribe-queue N     service --subscribe-queue (stdio mode)
  --dir-watch-interval MS service --dir-watch-interval (stdio mode)
  --profile-config FILE   service --profile-config (trich-init/v1 profile
                          config, stdio mode only)
  --opencode-fixture FILE service fixture events JSONL (stdio mode)
  --opencode-url URL      service live opencode adapter URL (stdio mode)
  --opencode-token-env V  env var name holding the opencode bearer token
                          (stdio mode; the value is never read or printed)
  --opencode-mounts-fixture FILE
                          service --opencode-mounts-fixture deterministic
                          code-mounts candidates JSON (stdio mode)
  --opencode-supervisor PATH
                          service --opencode-supervisor container supervisor
                          path (stdio mode)
  --proc-root PATH        service --proc-root fixture/procfs root (stdio mode)
  --proc-tick-ms N        service --proc-tick-ms interval 1..60000 (stdio mode)
  --proc-manual-tick      service --proc-manual-tick deterministic virtual
                          clock (test-only, stdio mode)
  --processes-access MODE service --processes-access host|socket|off
                          (stdio mode; default host)
  --timeout MS            per-request response timeout (default 30000)
  --help                  show this help

hello requests the "processes" capability. Host stdio edit/command sessions are
granted it by default; host socket sessions still require the service
host_token (which this CLI never reads), read-only is always denied, and
--processes-access socket/off follow the service policy.

--runtime is a shortcut for --socket DIR/context.sock --token-file DIR/token.
It cannot be combined with --socket, --token-file, --token-env, or a non-empty
TRICH_AGENT_TOKEN (including the TRICH_AGENT_* environment forms), and the other
service launch options remain stdio-only. The service uses the CLI process
current directory as its initial buffer workspace. Token values are never
printed.

commands (JSON object with string "op"; optional "base_seq" on mutations,
optional "id" echoed by the service):
  hello                                cached handshake response
  view | seq                           read structured view / current seq
  state                                read canonical state/frame/view
  open    {path, base_seq?}            open workspace-relative file
  type    {text, base_seq?}            apply ["type", text]
  key     {keys, base_seq?}            apply ["key", keys]
  edit    {event:[...], base_seq?}     apply one event array
          {events:[[...],...]}         apply event arrays in order
  mark    {action?, base_seq?}         apply set-mark (default), unset-mark,
                                       mark-exchange, or toggle-mark (C-space)
  copy | cut | cut-line | paste | yank | yank-roll {base_seq?}
                                       apply editable region/clipboard command;
                                       copy/cut/cut-line pass through the
                                       bounded clipboard response payload
  yank-text {text, base_seq?}          apply external clipboard text paste
  set-mark | unset-mark | mark-exchange | kill-line | paste-roll
                                       aliases for the editing commands above
  region-edit {action, text?, base_seq?}
                                       alias dispatcher for mark/region actions
  indent-line | indent-region | indent-buffer {width?, base_seq?}
                                       apply ["command","indent line|region|buffer",
                                       width?]; width 1..16 or "tab"/"tabs"
  unindent-line | unindent-region | unindent-buffer {width?, base_seq?}
                                       apply unindent line/region/buffer; width 1..16
  indent-rigidly {width?|count?, base_seq?}
                                       apply ["command","indent rigidly", width?]
  untabify {width?, base_seq?}         apply ["command","untabify", width?] (1..16)
  comment-region {action?, base_seq?}  apply comment/uncomment/toggle comment region
                                       (action: comment default, uncomment, toggle)
  uncomment-region | toggle-comment-region {base_seq?}
                                       region comment command aliases
  flush-trailing-whitespace {buffer?|all?, base_seq?}
                                       apply ["command","flush trailing whitespace"]
                                       (buffer/all:true selects whole buffer)
  flush-lines | keep-lines {pattern, regex?, base_seq?}
                                       apply ["command","flush lines|keep lines",
                                       pattern]; literal default, regex:true RE2
  flush-lines-regex | keep-lines-regex {pattern, base_seq?}
                                       regex line-filter aliases
  trim    {base_seq?}                  apply ["command","trim"] around point
  delete-next-word | delete-previous-word {base_seq?}
                                       apply delete next/previous word
                                       (bounded kill-ring clipboard response)
  capitalize-word | lowercase-word | uppercase-word {base_seq?}
                                       apply Electron-Bred word casing group
  transpose-words | transpose-chars {base_seq?}
                                       apply word/char transposition
  count-region {base_seq?}             apply non-mutating region count echo
  top-level-start | top-level-end {base_seq?}
                                       apply line/indentation top-level jump
  search  {text, base_seq?}            apply C-s then type text (2 seqs)
  save    {path?, base_seq?}           save current buffer
  save-as {path, overwrite?, view?, base_seq?}
                                       op save-as (new workspace-confined path;
                                       existing targets need overwrite:true)
  save-all {overwrite?, base_seq?}     op save-all (save all modified
                                       file-backed editable buffers)
  revert-buffer {view?, base_seq?}     op revert-buffer (reload focused
                                       editable buffer from disk; no write)
  close-buffer {view?/session?/path?/dir?, base_seq?}
                                       op close-buffer (close editable/Dir)
  open-file {path, line?, col?, open_in?, orientation?, create?, base_seq?}
                                       op open-file (workspace-confined)
  open-dir {path?, open_in?, orientation?, show_hidden?, show_backups?,
           base_seq?}                  op open-dir listing surface
  dir     {action?, view?, pane?, delta?, index?, row?, value?, path?,
           name?, from?, to?, content?, mode?, target?, link?, dest?,
           destination?, source?, recursive?, open_in?, orientation?,
           toggle?, show_hidden?, show_backups?, base_seq?}
                                       op dir listing state/file ops
                                       (marks/delete-marks/copy-marks with
                                       to/recursive; chmod/touch/link;
                                       show-hidden/show-backups included)
  goto-home {replace?, open_in?, base_seq?}
                                       op goto-home (ordinary HOME Dir, displayed ~)
  goto-definition {base_seq?}          op goto-definition (tag at point)
  symbol-at-point {view?, path?, line?, col?, content_revision?,
                   limit?/max_results?, timeout_ms?}
                                       op symbol-at-point (read-only symbol
                                       at focused point; structured JSON
                                       candidates/providence; no base_seq)
  definition {symbol?, view?, path?, line?, col?, content_revision?,
              limit?/max_results?, timeout_ms?, open?, open_in?,
              orientation?, candidate_id?}
                                       op definition (read-only candidate
                                       query; open:true opens unique/selected
                                       candidate; no base_seq)
  references {symbol?, view?, path?, line?, col?, content_revision?,
              include_declaration?, limit?/max_results?, timeout_ms?}
                                       op references (bounded reference
                                       results across roots; no base_seq)
  workspace-symbol {query, kind?, root_id?, scope?, limit?/max_results?,
                    timeout_ms?}
                                       op workspace-symbol (bounded search
                                       across active roots; query never
                                       echoed; no base_seq)
  symbol-cancel {query_id?|request_id?}
                                       op symbol-cancel (cancel running
                                       symbol queries for this client)
  focus   {view?|session?|path?|dir?|pane?, base_seq?}
                                       op focus
  bury    {view?|session?/path?/dir?, base_seq?}
                                       op bury (MRU ring demote/switch)
  tab     {action?, view?/session?/path?/dir?, pane?, tab_index?, base_seq?}
                                       op tab (select/next/prev/close;
                                       tab_index non-negative occurrence)
  pane    {action?, orientation?, split?, edge?, ratio?, delta?,
           view?/session?/path?/dir?, pane?, base_seq?}
                                       op pane (split/focus/close/max/resize;
                                       resize takes ratio or delta)
  history {action?, pane?, base_seq?}  op history (back/forward)
  view-scroll {pane?|view?/session?/path?/dir?, x?, y?, dx?, dy?, base_seq?}
                                       op view-scroll
  view-range {view?/session?/path?/dir?, start_line?, count?}
                                       op view-range (read-only bounded range)
  view-point {view?/session?/path?/dir?, line, col?}
                                       op view-point (read-only click map)
  attention {action?, index?, attention_id?, kind?, base_seq?}
                                       op attention (list/next/prev/focus)
  code-prompt {session?, text, base_seq?}
                                       op code-prompt
  code-steer {session?, text, base_seq?}
                                       op code-steer
  code-interrupt {session?, base_seq?}
                                       op code-interrupt
  code-permission {session?, request_id?, decision?, base_seq?}
                                       op code-permission
  code-question {session?, form_id?, answer?, cancel?, base_seq?}
                                       op code-question
  code-session {action?, title?, agent?, parent?, model?, provider?,
                provider_id?/providerID?, variant?, session?/session_id?,
                adapter?/adapter_id?, base_seq?}
                                       op code-session (create/attach)
  code-row {action?, session?, view?, row_id?, index?, delta?,
            action_index?, base_seq?}
                                       op code-row (move/select/activate;
                                       action_index only with activate)
  code-config {action?, kind?/item?/catalog?, session?, view?,
               adapter?/adapter_id?, agent?, model?, provider?/
               provider_id?/providerID?, variant?, base_seq?}
                                       op code-config (list/status/agent/model)
  code-mounts {work?}                  op code-mounts (read-only candidates/
                                       defaults; no base_seq)
  shell-run {action?, view?, surface?, command?, command_source?, line?, col?,
             start_line?, end_line?, cwd?, timeout_ms?, base_seq?}
                                       op shell-run (run/rerun in buffer;
                                       command_source line/region/code resolves
                                       the command from the focused editable
                                       buffer)
  shell-interrupt {view?}              op shell-interrupt (stop running command)
  shell-open                           op shell-open (open/reuse persistent interactive Shell)
  shell-input {action?, direction?, view?, input?, base_seq?}
                                       op shell-input (enter/history/clear/rerun)
  shell-error {action?, view?, line?}  op shell-error (next/prev/line diagnostic navigation)
  workspace-search {query?|pattern?, path?/prefix?/subdir?, regex?, mode?,
             case_sensitive?, ignore_case?, max_results?/limit?, timeout_ms?}
                                       op workspace-search (bounded async
                                       workspace search; literal default, 200
                                       match default cap, workspace-confined)
  workspace-search-cancel {search_id?|request_id?}
                                       op workspace-search-cancel (cancel one
                                       running search or all for this client)
  man     {page, section?, timeout_ms?}
                                       op man (bounded async system man read;
                                       safe lowercase page token, optional
                                       section, plain text/lines/sections/links;
                                       read-only+ roles, no seq/state mutation)
  man-cancel {man_id?|request_id?}     op man-cancel (cancel one running man
                                       read or all for this client)
  top     {open_in?, orientation?, base_seq?}
                                       op top (open/focus singleton processes
                                       view; edit/command + processes grant;
                                       open_in current/split, orientation
                                       vertical/horizontal; mutating)
  processes {action, view?, ...}       op processes (edit/command + processes
                                       grant; view optional target):
    sort {key, direction?, toggle?}    mutating; key/direction/toggle
    filter {value}                     mutating; string value (empty clears)
    clear-filter                       mutating
    move {delta?|index?|row?|row_id?, to?}
                                       mutating; to top/bottom
    select {row?|index?|row_id?}       mutating
    scroll {y?|dy?|delta?}             mutating; y >= 0
    refresh                            no base_seq; seq unchanged
    tick                               no base_seq; test-only manual tick
    toggle-pause {paused?|toggle?}     mutating; freeze/resume sampling
    close                              mutating; destroys singleton view
  subscribe {since_seq?}               op subscribe (response only; events
                                       are not emitted by this CLI)
  lifecycle {action?}                  op lifecycle (status default, quit;
                                       command role; no base_seq)
  restore-save                         op restore-save (command role; no
                                       base_seq)
  quit                                 apply ["command","quit"] and close
  raw     {request:{...}, track?}      send a raw protocol request as-is
                                       (does not advance agent seq unless track)

Mutations and semantic precondition ops send base_seq: the command's explicit
base_seq when present, otherwise the last successful snapshot seq tracked by
the CLI. A stale base_seq returns the service conflict response (ok:false,
code:"conflict", with current_seq/state/frame/view) without mutating or
writing the workspace.

exit codes: 0 all ok, 2 usage/startup, 3 service rejected a command,
            4 CLI command error, 5 transport/session failure`

class UsageError extends Error {}

function parseArgs(argv) {
  const opts = {
    work: null,
    bin: Process.env.TRICH_AGENT_BIN || defaultBin,
    session: Process.env.TRICH_AGENT_SESSION || null,
    source: Process.env.TRICH_AGENT_SOURCE || null,
    actor: Process.env.TRICH_AGENT_ACTOR || null,
    contextId: null,
    role: null,
    subscribeQueue: null,
    dirWatchInterval: null,
    profileConfig: null,
    opencodeFixture: null,
    opencodeUrl: null,
    opencodeTokenEnv: null,
    opencodeMountsFixture: null,
    opencodeSupervisor: null,
    procRoot: null,
    procTickMs: null,
    procManualTick: false,
    processesAccess: null,
    runtime: Process.env.TRICH_AGENT_RUNTIME || null,
    socket: Process.env.TRICH_AGENT_SOCKET || null,
    tokenFile: Process.env.TRICH_AGENT_TOKEN_FILE || null,
    tokenEnv: Process.env.TRICH_AGENT_TOKEN_ENV || null,
    timeoutMs: 30000,
    script: null,
  }
  const explicit = new Set()

  function takeValue(i, arg) {
    const eq = arg.indexOf('=')

    if (eq >= 0)
      return [ arg.slice(eq + 1), i ]
    if (i + 1 >= argv.length)
      throw new UsageError('missing value for ' + arg)
    return [ argv[ i + 1 ], i + 1 ]
  }

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[ i ]
    const name = arg.startsWith('--') && arg.indexOf('=') >= 0 ? arg.slice(0, arg.indexOf('=')) : arg

    if (name == '--help' || name == '-h')
      opts.help = true
    else if (name == '--bin') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.bin = v
      explicit.add('--bin')
    }
    else if (name == '--session') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.session = v
    }
    else if (name == '--actor') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.actor = v
    }
    else if (name == '--source') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.source = v
    }
    else if (name == '--runtime' || name == '--runtime-dir') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.runtime = v
      explicit.add(name)
    }
    else if (name == '--socket') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.socket = v
      explicit.add('--socket')
    }
    else if (name == '--token-file') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.tokenFile = v
      explicit.add('--token-file')
    }
    else if (name == '--token-env') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.tokenEnv = v
      explicit.add('--token-env')
    }
    else if (name == '--context-id') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.contextId = v
      explicit.add('--context-id')
    }
    else if (name == '--role') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.role = v
    }
    else if (name == '--subscribe-queue') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.subscribeQueue = parseNonNegInt(v, '--subscribe-queue', 1)
      explicit.add('--subscribe-queue')
    }
    else if (name == '--dir-watch-interval') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.dirWatchInterval = parseNonNegInt(v, '--dir-watch-interval', 0)
      explicit.add('--dir-watch-interval')
    }
    else if (name == '--profile-config') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      if (v == '' || v.indexOf('\0') >= 0 || v.indexOf('\r') >= 0 ||
          v.indexOf('\n') >= 0)
        throw new UsageError('--profile-config needs a non-empty path without control characters')
      opts.profileConfig = v
      explicit.add('--profile-config')
    }
    else if (name == '--opencode-fixture') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.opencodeFixture = v
      explicit.add('--opencode-fixture')
    }
    else if (name == '--opencode-url') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.opencodeUrl = v
      explicit.add('--opencode-url')
    }
    else if (name == '--opencode-token-env') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.opencodeTokenEnv = v
      explicit.add('--opencode-token-env')
    }
    else if (name == '--opencode-mounts-fixture') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.opencodeMountsFixture = v
      explicit.add('--opencode-mounts-fixture')
    }
    else if (name == '--opencode-supervisor') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.opencodeSupervisor = v
      explicit.add('--opencode-supervisor')
    }
    else if (name == '--proc-root') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      if (v == '' || v.indexOf('\0') >= 0 || v.indexOf('\r') >= 0 ||
          v.indexOf('\n') >= 0)
        throw new UsageError('--proc-root needs a non-empty path without control characters')
      opts.procRoot = v
      explicit.add('--proc-root')
    }
    else if (name == '--proc-tick-ms') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.procTickMs = parseNonNegInt(v, '--proc-tick-ms', 1)
      if (opts.procTickMs > 60000)
        throw new UsageError('--proc-tick-ms must be at most 60000')
      explicit.add('--proc-tick-ms')
    }
    else if (name == '--proc-manual-tick') {
      if (arg.indexOf('=') >= 0)
        throw new UsageError('--proc-manual-tick does not take a value')
      opts.procManualTick = true
      explicit.add('--proc-manual-tick')
    }
    else if (name == '--processes-access') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      if (v != 'host' && v != 'socket' && v != 'off')
        throw new UsageError('--processes-access must be host, socket, or off')
      opts.processesAccess = v
      explicit.add('--processes-access')
    }
    else if (name == '--timeout') {
      let v

      ;[ v, i ] = takeValue(i, arg)
      opts.timeoutMs = parseNonNegInt(v, '--timeout', 1)
    }
    else if (arg.startsWith('-') && arg != '-')
      throw new UsageError('unknown option: ' + arg)
    else if (opts.script == null)
      opts.script = arg
    else
      throw new UsageError('unexpected argument: ' + arg)
  }

  if (!opts.help && opts.runtime != null) {
    if (opts.runtime == '')
      throw new UsageError('--runtime requires a directory path')
    if (opts.socket != null)
      throw new UsageError('--runtime cannot be combined with ' +
                           (explicit.has('--socket') ? '--socket' : 'TRICH_AGENT_SOCKET'))
    if (opts.tokenFile != null)
      throw new UsageError('--runtime cannot be combined with ' +
                           (explicit.has('--token-file') ? '--token-file'
                                                         : 'TRICH_AGENT_TOKEN_FILE'))
    if (opts.tokenEnv != null)
      throw new UsageError('--runtime cannot be combined with ' +
                           (explicit.has('--token-env') ? '--token-env'
                                                        : 'TRICH_AGENT_TOKEN_ENV'))
    if (Process.env.TRICH_AGENT_TOKEN != null &&
        Process.env.TRICH_AGENT_TOKEN.trim() != '')
      throw new UsageError('--runtime cannot be combined with TRICH_AGENT_TOKEN')
    for (const flag of [
      '--bin',
      '--context-id',
      '--subscribe-queue',
      '--dir-watch-interval',
      '--profile-config',
      '--opencode-fixture',
      '--opencode-url',
      '--opencode-token-env',
      '--opencode-mounts-fixture',
      '--opencode-supervisor',
      '--proc-root',
      '--proc-tick-ms',
      '--proc-manual-tick',
      '--processes-access',
    ]) {
      if (explicit.has(flag))
        throw new UsageError('--runtime cannot be combined with ' + flag +
                             ' (stdio-only)')
    }
  }
  if (!opts.help && opts.socket != null && opts.profileConfig != null)
    throw new UsageError('--profile-config is stdio-only and cannot be combined with --socket')
  if (!opts.help && opts.socket != null) {
    for (const flag of [ '--proc-root', '--proc-tick-ms', '--proc-manual-tick',
                         '--processes-access' ]) {
      if (explicit.has(flag))
        throw new UsageError(flag + ' is stdio-only and cannot be combined with --socket')
    }
  }
  if (!opts.help && opts.script == null)
    opts.script = '-'
  if (opts.session != null && opts.actor == null)
    opts.actor = 'agent:' + opts.session
  if (opts.source == null)
    opts.source = 'agent'
  if (opts.actor == null)
    opts.actor = 'agent:cli'
  return opts
}

function parseNonNegInt(text, name, min) {
  if (!/^[0-9]+$/.test(text))
    throw new UsageError(name + ' must be an integer')
  const n = Number(text)

  if (!Number.isSafeInteger(n) || n < min)
    throw new UsageError(name + ' must be >= ' + min)
  return n
}

function writeJson(obj) {
  Process.stdout.write(JSON.stringify(obj) + '\n')
}

function cliError(lastSeq, id, code, message) {
  return {
    v: 1,
    type: 'cli_error',
    id: id === undefined ? null : id,
    ok: false,
    code,
    error: message,
    seq: lastSeq,
  }
}

function isValidObject(v) {
  return v != null && typeof v == 'object' && !Array.isArray(v)
}

function isEventArray(v) {
  if (!Array.isArray(v) || v.length == 0)
    return false
  if (typeof v[ 0 ] != 'string')
    return false
  for (let i = 1; i < v.length; i++) {
    const x = v[ i ]

    if (typeof x != 'string' && typeof x != 'number')
      return false
  }
  return true
}

function fieldTypeError(key, value, kind) {
  if (kind == 'string' && typeof value != 'string')
    return key + ' must be a string'
  if (kind == 'string_or_int' && typeof value != 'string' &&
      (typeof value != 'number' || Number.isSafeInteger(value) == false))
    return key + ' must be a string or integer'
  if (kind == 'number' &&
      (typeof value != 'number' || Number.isFinite(value) == false))
    return key + ' must be a finite number'
  if (kind == 'int' && (typeof value != 'number' || Number.isSafeInteger(value) == false))
    return key + ' must be an integer'
  if (kind == 'bool' && typeof value != 'boolean')
    return key + ' must be a boolean'
  if (kind == 'string_or_string_array') {
    if (typeof value == 'string')
      return null
    if (Array.isArray(value) && value.every(x => typeof x == 'string'))
      return null
    return key + ' must be a string or array of strings'
  }
  if (kind == 'object' && isValidObject(value) == false)
    return key + ' must be an object'
  return null
}

function buildSemanticRequest(op, common, cmd, fields, baseSeq) {
  const req = { ...common, op }

  for (const key of Object.keys(fields)) {
    if (cmd[ key ] === undefined)
      continue
    const err = fieldTypeError(key, cmd[ key ], fields[ key ])

    if (err != null)
      return { error: err }
    req[ key ] = cmd[ key ]
  }
  if (baseSeq !== undefined)
    req.base_seq = baseSeq
  return { req }
}

function unknownField(cmd, allowed) {
  for (const key of Object.keys(cmd)) {
    if (key == 'op' || key == 'id' || key == 'base_seq')
      continue
    if (allowed.includes(key) == false)
      return key
  }
  return null
}

// Documented `processes` actions (PROCESSES.md §2.1). Mutating actions use
// tracked base_seq; refresh/tick are read-only (no base_seq, seq unchanged).
// No signal/action ops are exposed (todo 063 is owner-gated).
const PROCESSES_ACTIONS = {
  sort: {
    mutating: true,
    fields: { key: 'string', direction: 'string', toggle: 'bool' },
    required: [ 'key' ],
  },
  filter: {
    mutating: true,
    fields: { value: 'string' },
    required: [ 'value' ],
  },
  'clear-filter': { mutating: true, fields: {} },
  move: {
    mutating: true,
    fields: { delta: 'int', index: 'int', row: 'int', row_id: 'string',
              to: 'string' },
  },
  select: {
    mutating: true,
    fields: { index: 'int', row: 'int', row_id: 'string' },
  },
  scroll: {
    mutating: true,
    fields: { y: 'int', dy: 'int', delta: 'int' },
  },
  refresh: { mutating: false, fields: {} },
  tick: { mutating: false, fields: {} },
  'toggle-pause': { mutating: true, fields: { paused: 'bool', toggle: 'bool' } },
  close: { mutating: true, fields: {} },
}

function validateFieldTypes(cmd, fields, label) {
  for (const key of Object.keys(fields)) {
    if (cmd[ key ] === undefined)
      continue
    const err = fieldTypeError(key, cmd[ key ], fields[ key ])

    if (err != null)
      return label + '.' + err
  }
  return null
}

function aliasField(cmd, keys, label) {
  let found = 0
  let value

  for (const key of keys) {
    if (cmd[ key ] === undefined)
      continue
    if (typeof cmd[ key ] != 'string')
      return { error: label + '.' + key + ' must be a string' }
    if (found > 0 && cmd[ key ] != value)
      return { error: label + ' ' + keys.join('/') + ' aliases disagree' }
    value = cmd[ key ]
    found++
  }
  if (found == 0)
    return { present: false }
  return { present: true, value }
}

function checkNonNegIntField(cmd, key, label, max) {
  if (cmd[ key ] === undefined)
    return null
  const value = cmd[ key ]

  if (typeof value != 'number' || Number.isSafeInteger(value) == false ||
      value < 0)
    return label + '.' + key + ' must be a non-negative integer'
  if (max !== undefined && value > max)
    return label + '.' + key + ' must be at most ' + max
  return null
}

function markEventFor(action) {
  switch (action) {
  case 'set':
  case 'set-mark':
  case 'mark-set':
  case 'mark':
    return [ 'command', 'set-mark' ]
  case 'unset':
  case 'unset-mark':
  case 'mark-unset':
  case 'clear-mark':
    return [ 'command', 'unset-mark' ]
  case 'exchange':
  case 'mark-exchange':
  case 'exchange-mark':
    return [ 'command', 'mark-exchange' ]
  case 'toggle':
  case 'toggle-mark':
    return [ 'key', 'C-space' ]
  }
  return null
}

function simpleEditEventFor(action) {
  switch (action) {
  case 'copy':
  case 'copy-region':
    return [ 'command', 'copy' ]
  case 'cut':
  case 'cut-region':
    return [ 'command', 'cut' ]
  case 'cut-line':
  case 'kill':
  case 'kill-line':
    return [ 'command', 'cut-line' ]
  case 'paste':
  case 'yank':
    return [ 'command', 'yank' ]
  case 'yank-roll':
  case 'paste-roll':
    return [ 'command', 'yank-roll' ]
  }
  return null
}

function editKeyCommandFor(op) {
  switch (op) {
  case 'delete-next-word':
    return 'delete next word'
  case 'delete-previous-word':
    return 'delete previous word'
  case 'capitalize-word':
    return 'capitalize word'
  case 'lowercase-word':
    return 'lowercase word'
  case 'uppercase-word':
    return 'uppercase word'
  case 'transpose-words':
    return 'transpose words'
  case 'transpose-chars':
    return 'transpose chars'
  case 'count-region':
    return 'count region'
  case 'top-level-start':
    return 'top level start'
  case 'top-level-end':
    return 'top level end'
  }
  return null
}

function editWidthArg(value, key, allowTabs) {
  const allowed = allowTabs ? ' or "tab"/"tabs"' : ''

  if (value === undefined)
    return {}
  if (typeof value == 'string' && allowTabs &&
      (value == 'tab' || value == 'tabs'))
    return { arg: 'tabs' }
  if (typeof value != 'number' || Number.isSafeInteger(value) == false ||
      value < 1 || value > 16)
    return { error: key + ' must be an integer 1..16' + allowed }
  return { arg: String(value) }
}

function editPatternField(cmd, op) {
  let found = 0
  let pattern

  for (const key of [ 'pattern', 'needle' ]) {
    if (cmd[ key ] === undefined)
      continue
    found++
    pattern = cmd[ key ]
  }
  if (found == 0)
    return { error: op + ' needs a non-empty string pattern' }
  if (found > 1)
    return { error: op + ' accepts only one of pattern or needle' }
  if (typeof pattern != 'string' || pattern == '')
    return { error: op + '.pattern must be a non-empty string' }
  if (pattern.indexOf('\0') >= 0)
    return { error: op + '.pattern must not contain NUL' }
  if (Buffer.byteLength(pattern, 'utf8') > 1024)
    return { error: op + '.pattern must be at most 1024 bytes' }
  return { pattern }
}

function redactEditOpsRegexError(res) {
  if (res == null || res.ok === true || res.code != 'event_failed' ||
      typeof res.error != 'string' ||
      res.error.indexOf('invalid regex') != 0)
    return res
  return { ...res, error: 'invalid regex pattern' }
}

function lstatOrNull(path) {
  try {
    return Fs.lstatSync(path)
  }
  catch (err) {
    if (err.code == 'ENOENT')
      return null
    throw err
  }
}

function checkTokenFile(path, missingMessage = 'token file not found') {
  let st

  try {
    st = lstatOrNull(path)
  }
  catch (err) {
    throw new UsageError('cannot inspect token file: ' + err.message)
  }
  if (st == null)
    throw new UsageError(missingMessage + ': ' + path)
  if (st.isSymbolicLink() || st.isFile() == 0)
    throw new UsageError('token file is not a regular file: ' + path)
  if (st.uid != Process.geteuid())
    throw new UsageError('token file is not owned by current user: ' + path)
  if ((st.mode & 0o077) != 0)
    throw new UsageError('token file permissions must not allow group/other access ' +
                         '(want 0600): ' + path)
}

function resolveRuntime(opts) {
  const runtime = Path.resolve(opts.runtime)
  let st

  try {
    st = lstatOrNull(runtime)
  }
  catch (err) {
    throw new UsageError('cannot inspect runtime directory: ' + err.message)
  }
  if (st == null)
    throw new UsageError('runtime directory not found: ' + runtime)
  if (st.isSymbolicLink() || st.isDirectory() == 0)
    throw new UsageError('runtime path is not a directory: ' + runtime)
  if (st.uid != Process.geteuid())
    throw new UsageError('runtime directory is not owned by current user: ' + runtime)

  const socket = Path.join(runtime, 'context.sock')

  try {
    st = lstatOrNull(socket)
  }
  catch (err) {
    throw new UsageError('cannot inspect runtime socket: ' + err.message)
  }
  if (st == null)
    throw new UsageError('runtime socket not found: ' + socket)
  if (st.isSymbolicLink() || st.isSocket() == 0)
    throw new UsageError('runtime socket is not a Unix socket: ' + socket)
  if (st.uid != Process.geteuid())
    throw new UsageError('runtime socket is not owned by current user: ' + socket)

  const tokenFile = Path.join(runtime, 'token')

  checkTokenFile(tokenFile, 'runtime token file not found')
  opts.socket = socket
  opts.tokenFile = tokenFile
}

function resolveSocketToken(opts) {
  if (opts.tokenFile != null) {
    checkTokenFile(opts.tokenFile, 'token file not found')
    let text

    try {
      text = Fs.readFileSync(opts.tokenFile, 'utf8')
    }
    catch (err) {
      throw new UsageError('cannot read --token-file: ' + err.message)
    }
    const tok = text.trim()

    if (tok == '')
      throw new UsageError('token file is empty: ' + opts.tokenFile)
    return tok
  }
  if (opts.tokenEnv != null) {
    const tok = Process.env[ opts.tokenEnv ]

    if (tok == null || tok.trim() == '')
      throw new UsageError('token environment variable is unset or empty: ' + opts.tokenEnv)
    return tok.trim()
  }
  if (Process.env.TRICH_AGENT_TOKEN != null && Process.env.TRICH_AGENT_TOKEN.trim() != '')
    return Process.env.TRICH_AGENT_TOKEN.trim()
  throw new UsageError('socket mode needs --token-file, --token-env, or TRICH_AGENT_TOKEN')
}

async function main() {
  let opts

  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (err) {
    if (err instanceof UsageError) {
      Process.stderr.write('agent-cli: ' + err.message + '\n\n' + USAGE + '\n')
      Process.exitCode = 2
      return
    }
    throw err
  }

  if (opts.help) {
    Process.stdout.write(USAGE + '\n')
    return
  }

  let socketToken = null

  if (opts.runtime != null) {
    try {
      resolveRuntime(opts)
    }
    catch (err) {
      if (err instanceof UsageError) {
        Process.stderr.write('agent-cli: ' + err.message + '\n\n' + USAGE + '\n')
        Process.exitCode = 2
        return
      }
      throw err
    }
  }

  if (opts.socket != null) {
    try {
      socketToken = resolveSocketToken(opts)
    }
    catch (err) {
      if (err instanceof UsageError) {
        Process.stderr.write('agent-cli: ' + err.message + '\n\n' + USAGE + '\n')
        Process.exitCode = 2
        return
      }
      throw err
    }
  }
  else if (!Fs.existsSync(opts.bin)) {
    Process.stderr.write('agent-cli: service binary not found: ' + opts.bin + '\n')
    Process.exitCode = 2
    return
  }

  const serviceArgs = [ '--protocol', 'stdio', '--protocol-version', '1' ]

  if (opts.contextId != null)
    serviceArgs.push('--context-id', opts.contextId)
  if (opts.role != null)
    serviceArgs.push('--role', opts.role)
  if (opts.subscribeQueue != null)
    serviceArgs.push('--subscribe-queue', String(opts.subscribeQueue))
  if (opts.dirWatchInterval != null)
    serviceArgs.push('--dir-watch-interval', String(opts.dirWatchInterval))
  if (opts.profileConfig != null)
    serviceArgs.push('--profile-config', opts.profileConfig)
  if (opts.opencodeFixture != null)
    serviceArgs.push('--opencode-fixture', opts.opencodeFixture)
  if (opts.opencodeUrl != null)
    serviceArgs.push('--opencode-url', opts.opencodeUrl)
  if (opts.opencodeTokenEnv != null)
    serviceArgs.push('--opencode-token-env', opts.opencodeTokenEnv)
  if (opts.opencodeMountsFixture != null)
    serviceArgs.push('--opencode-mounts-fixture', opts.opencodeMountsFixture)
  if (opts.opencodeSupervisor != null)
    serviceArgs.push('--opencode-supervisor', opts.opencodeSupervisor)
  if (opts.procRoot != null)
    serviceArgs.push('--proc-root', opts.procRoot)
  if (opts.procTickMs != null)
    serviceArgs.push('--proc-tick-ms', String(opts.procTickMs))
  if (opts.procManualTick)
    serviceArgs.push('--proc-manual-tick')
  if (opts.processesAccess != null)
    serviceArgs.push('--processes-access', opts.processesAccess)

  let session

  try {
    if (opts.socket != null) {
      session = new ContextSession({
        socket: opts.socket,
        token: socketToken,
        source: opts.source,
        actor: opts.actor,
        timeoutMs: opts.timeoutMs,
      })
      await session.ready()
    }
    else {
      session = new ContextSession({
        bin: opts.bin,
        args: serviceArgs,
        source: opts.source,
        actor: opts.actor,
        timeoutMs: opts.timeoutMs,
      })
    }
  }
  catch (err) {
    Process.stderr.write('agent-cli: cannot start service: ' + err.message + '\n')
    Process.exitCode = 2
    return
  }

  let lastSeq = 0
  let helloResponse = null
  let hadServiceError = false
  let hadCliError = false
  let hadTransportError = false
  let stop = false

  try {
    const helloReq = {
      id: 'hello',
      op: 'hello',
      protocol: 'trich-context',
      protocol_version: 1,
      capabilities: [ 'processes' ],
    }

    if (opts.socket != null) {
      helloReq.token = socketToken
      helloReq.role = opts.role != null ? opts.role : 'edit'
    }
    else if (opts.role != null)
      helloReq.role = opts.role
    const hello = await session.request(helloReq)

    if (!hello.ok) {
      writeJson(hello)
      Process.stderr.write('agent-cli: hello failed: ' +
                           (hello.error || hello.code || 'unknown error') + '\n')
      await session.close()
      Process.exitCode = 2
      return
    }
    helloResponse = hello
    lastSeq = hello.seq

    function markResponse(res) {
      if (res && typeof res.seq == 'number' && res.seq >= 0 && res.ok === true)
        lastSeq = res.seq
      if (res && res.ok !== true)
        hadServiceError = true
    }

    function baseSeqFor(cmd) {
      if (cmd.base_seq !== undefined && cmd.base_seq !== null)
        return cmd.base_seq
      return lastSeq
    }

    async function send(req) {
      const res = await session.request(req)

      markResponse(res)
      writeJson(res)
      return res
    }

    function cliFail(id, code, message) {
      hadCliError = true
      const out = cliError(lastSeq, id, code, message)

      writeJson(out)
      return out
    }

    async function applyEvent(cmd, event, baseSeq) {
      const req = { op: 'apply', event, base_seq: baseSeq }

      if (cmd.id !== undefined)
        req.id = cmd.id
      return session.request(req)
    }

    async function applyAndSend(cmd, event) {
      const res = await applyEvent(cmd, event, baseSeqFor(cmd))

      markResponse(res)
      writeJson(res)
      return res
    }

    async function applyEditOps(cmd, event, redactRegex = false) {
      const res = await applyEvent(cmd, event, baseSeqFor(cmd))
      const out = redactRegex ? redactEditOpsRegexError(res) : res

      markResponse(out)
      writeJson(out)
      return out
    }

    async function semantic(cmd, common, op, fields, withBaseSeq = true) {
      const built = buildSemanticRequest(op, common, cmd, fields,
                                         withBaseSeq ? baseSeqFor(cmd) : undefined)

      if (built.error != null)
        return cliFail(cmd.id, 'cli_invalid_command', built.error)
      return send(built.req)
    }

    async function handleCommand(cmd) {
      if (!isValidObject(cmd))
        return cliFail(null, 'cli_invalid_command', 'command must be a JSON object')
      const op = cmd.op

      if (typeof op != 'string')
        return cliFail(cmd.id, 'cli_invalid_command', 'command needs a string op')
      const common = {}

      if (cmd.id !== undefined)
        common.id = cmd.id

      switch (op) {
      case 'hello':
        // Cached handshake; does not consume seq or re-send.
        writeJson(helloResponse)
        return helloResponse
      case 'view':
      case 'seq':
        return send({ ...common, op: 'view' })
      case 'state':
        return send({ ...common, op: 'state' })
      case 'open': {
        if (typeof cmd.path != 'string')
          return cliFail(cmd.id, 'cli_invalid_command', 'open needs a string path')
        return send({ ...common, op: 'open', path: cmd.path, base_seq: baseSeqFor(cmd) })
      }
      case 'type': {
        if (typeof cmd.text != 'string')
          return cliFail(cmd.id, 'cli_invalid_command', 'type needs a string text')
        const res = await applyEvent(cmd, [ 'type', cmd.text ], baseSeqFor(cmd))

        markResponse(res)
        writeJson(res)
        return res
      }
      case 'key': {
        if (typeof cmd.keys != 'string')
          return cliFail(cmd.id, 'cli_invalid_command', 'key needs a string keys')
        const res = await applyEvent(cmd, [ 'key', cmd.keys ], baseSeqFor(cmd))

        markResponse(res)
        writeJson(res)
        return res
      }
      case 'edit': {
        let events

        if (cmd.event !== undefined) {
          if (!isEventArray(cmd.event))
            return cliFail(cmd.id, 'cli_invalid_command',
                           'edit.event must be a non-empty array of strings/numbers')
          events = [ cmd.event ]
        }
        else if (cmd.events !== undefined) {
          if (!Array.isArray(cmd.events) || cmd.events.length == 0 ||
              eventsHasInvalid(cmd.events))
            return cliFail(cmd.id, 'cli_invalid_command',
                           'edit.events must be a non-empty array of event arrays')
          events = cmd.events
        }
        else
          return cliFail(cmd.id, 'cli_invalid_command', 'edit needs event or events')
        let base = baseSeqFor(cmd)
        let lastRes = null

        for (let i = 0; i < events.length; i++) {
          const res = await applyEvent(cmd, events[ i ], base)

          markResponse(res)
          lastRes = res
          if (!res.ok) {
            writeJson(res)
            return res
          }
          base = res.seq
        }
        writeJson(lastRes)
        return lastRes
      }
      case 'mark': {
        const bad = unknownField(cmd, [ 'action' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'mark does not accept field: ' + bad)
        const action = cmd.action === undefined ? 'set' : cmd.action

        if (typeof action != 'string')
          return cliFail(cmd.id, 'cli_invalid_command', 'mark.action must be a string')
        const event = markEventFor(action)

        if (event == null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'mark.action must be set, unset, exchange, or toggle')
        return applyAndSend(cmd, event)
      }
      case 'set-mark':
      case 'mark-set':
      case 'unset-mark':
      case 'mark-unset':
      case 'mark-exchange':
      case 'exchange-mark':
      case 'toggle-mark': {
        const bad = unknownField(cmd, [])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        return applyAndSend(cmd, markEventFor(op))
      }
      case 'copy':
      case 'cut':
      case 'cut-line':
      case 'kill-line':
      case 'paste':
      case 'yank':
      case 'yank-roll':
      case 'paste-roll': {
        const bad = unknownField(cmd, [])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        return applyAndSend(cmd, simpleEditEventFor(op))
      }
      case 'yank-text':
      case 'paste-text': {
        const bad = unknownField(cmd, [ 'text' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'yank-text does not accept field: ' + bad)
        if (typeof cmd.text != 'string' || cmd.text == '')
          return cliFail(cmd.id, 'cli_invalid_command',
                         'yank-text needs a non-empty string text')
        return applyAndSend(cmd, [ 'command', 'yank-text', cmd.text ])
      }
      case 'region-edit': {
        const bad = unknownField(cmd, [ 'action', 'text' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'region-edit does not accept field: ' + bad)
        if (typeof cmd.action != 'string' || cmd.action == '')
          return cliFail(cmd.id, 'cli_invalid_command',
                         'region-edit needs a non-empty string action')
        const action = cmd.action

        if (action == 'yank-text' || action == 'paste-text') {
          if (typeof cmd.text != 'string' || cmd.text == '')
            return cliFail(cmd.id, 'cli_invalid_command',
                           'region-edit yank-text needs a non-empty string text')
          return applyAndSend(cmd, [ 'command', 'yank-text', cmd.text ])
        }
        if (cmd.text !== undefined)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'region-edit text is only valid for yank-text')
        const event = simpleEditEventFor(action) || markEventFor(action)

        if (event == null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'region-edit action must be mark/copy/cut/paste/yank/yank-roll/yank-text')
        return applyAndSend(cmd, event)
      }
      case 'indent-line':
      case 'indent-region':
      case 'indent-buffer':
      case 'unindent-line':
      case 'unindent-region':
      case 'unindent-buffer': {
        const bad = unknownField(cmd, [ 'width' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        const indent = op.startsWith('indent-')
        const scope = op.slice(op.indexOf('-') + 1)
        const w = editWidthArg(cmd.width, op + '.width', indent)

        if (w.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', w.error)
        const event = [ 'command', (indent ? 'indent ' : 'unindent ') + scope ]

        if (w.arg !== undefined)
          event.push(w.arg)
        return applyEditOps(cmd, event)
      }
      case 'indent-rigidly':
      case 'indent-rigid': {
        const bad = unknownField(cmd, [ 'width', 'count' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        if (cmd.width !== undefined && cmd.count !== undefined)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' accepts width or count, not both')
        const raw = cmd.width !== undefined ? cmd.width : cmd.count
        const w = editWidthArg(raw, op + '.width', false)

        if (w.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', w.error)
        const event = [ 'command', 'indent rigidly' ]

        if (w.arg !== undefined)
          event.push(w.arg)
        return applyEditOps(cmd, event)
      }
      case 'untabify': {
        const bad = unknownField(cmd, [ 'width' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        const w = editWidthArg(cmd.width, op + '.width', false)

        if (w.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', w.error)
        const event = [ 'command', 'untabify' ]

        if (w.arg !== undefined)
          event.push(w.arg)
        return applyEditOps(cmd, event)
      }
      case 'comment-region': {
        const bad = unknownField(cmd, [ 'action' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        const action = cmd.action === undefined ? 'comment' : cmd.action

        if (typeof action != 'string' ||
            [ 'comment', 'uncomment', 'toggle' ].includes(action) == false)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + '.action must be comment, uncomment, or toggle')
        if (action == 'uncomment')
          return applyEditOps(cmd, [ 'command', 'uncomment region' ])
        if (action == 'toggle')
          return applyEditOps(cmd, [ 'command', 'toggle comment region' ])
        return applyEditOps(cmd, [ 'command', 'comment region' ])
      }
      case 'uncomment-region':
      case 'uncomment':
      case 'toggle-comment-region':
      case 'toggle-comment': {
        const bad = unknownField(cmd, [])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        if (op == 'uncomment-region' || op == 'uncomment')
          return applyEditOps(cmd, [ 'command', 'uncomment region' ])
        return applyEditOps(cmd, [ 'command', 'toggle comment region' ])
      }
      case 'flush-trailing-whitespace':
      case 'flush-trailing':
      case 'delete-trailing-whitespace': {
        const bad = unknownField(cmd, [ 'buffer', 'all' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        if (cmd.buffer !== undefined && typeof cmd.buffer != 'boolean')
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + '.buffer must be a boolean')
        if (cmd.all !== undefined && typeof cmd.all != 'boolean')
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + '.all must be a boolean')
        if (cmd.buffer !== undefined && cmd.all !== undefined &&
            cmd.buffer != cmd.all)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + '.buffer conflicts with .all')
        const event = [ 'command', 'flush trailing whitespace' ]

        if (cmd.buffer === true || cmd.all === true)
          event.push('buffer')
        return applyEditOps(cmd, event)
      }
      case 'flush-lines':
      case 'keep-lines':
      case 'flush-lines-regex':
      case 'keep-lines-regex': {
        const regexAlias = op.endsWith('-regex')
        const bad = unknownField(cmd, [ 'pattern', 'needle', 'regex' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        if (cmd.regex !== undefined && typeof cmd.regex != 'boolean')
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + '.regex must be a boolean')
        if (regexAlias && cmd.regex === false)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' implies regex:true')
        const p = editPatternField(cmd, op)

        if (p.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', p.error)
        const keep = op.startsWith('keep-')
        const regex = regexAlias || cmd.regex === true
        const core = (keep ? 'keep lines' : 'flush lines') +
                    (regex ? ' regex' : '')

        return applyEditOps(cmd, [ 'command', core, p.pattern ], true)
      }
      case 'trim': {
        const bad = unknownField(cmd, [])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        return applyEditOps(cmd, [ 'command', 'trim' ])
      }
      case 'delete-next-word':
      case 'delete-previous-word':
      case 'capitalize-word':
      case 'lowercase-word':
      case 'uppercase-word':
      case 'transpose-words':
      case 'transpose-chars':
      case 'count-region':
      case 'top-level-start':
      case 'top-level-end': {
        const bad = unknownField(cmd, [])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         op + ' does not accept field: ' + bad)
        return applyAndSend(cmd, [ 'command', editKeyCommandFor(op) ])
      }
      case 'search': {
        if (typeof cmd.text != 'string')
          return cliFail(cmd.id, 'cli_invalid_command', 'search needs a string text')
        const base = baseSeqFor(cmd)
        const r1 = await applyEvent(cmd, [ 'key', 'C-s' ], base)

        markResponse(r1)
        if (!r1.ok) {
          writeJson(r1)
          return r1
        }
        const r2 = await applyEvent(cmd, [ 'type', cmd.text ], r1.seq)

        markResponse(r2)
        writeJson(r2)
        return r2
      }
      case 'save': {
        if (cmd.path !== undefined && typeof cmd.path != 'string')
          return cliFail(cmd.id, 'cli_invalid_command', 'save.path must be a string')
        const req = { ...common, op: 'save', base_seq: baseSeqFor(cmd) }

        if (cmd.path !== undefined)
          req.path = cmd.path
        return send(req)
      }
      case 'save-as': {
        if (typeof cmd.path != 'string' || cmd.path == '')
          return cliFail(cmd.id, 'cli_invalid_command',
                         'save-as needs a non-empty string path')
        if (cmd.overwrite !== undefined && typeof cmd.overwrite != 'boolean')
          return cliFail(cmd.id, 'cli_invalid_command',
                         'save-as.overwrite must be a boolean')
        return semantic(cmd, common, 'save-as', {
          path: 'string',
          overwrite: 'bool',
          view: 'string',
        })
      }
      case 'save-all': {
        const bad = unknownField(cmd, [ 'overwrite' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'save-all does not accept field: ' + bad)
        return semantic(cmd, common, 'save-all', {
          overwrite: 'bool',
        })
      }
      case 'close-buffer': {
        const bad = unknownField(cmd, [ 'view', 'session', 'path', 'dir' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'close-buffer does not accept field: ' + bad)
        return semantic(cmd, common, 'close-buffer', {
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
        })
      }
      case 'revert-buffer':
        return semantic(cmd, common, 'revert-buffer', {
          view: 'string',
        })
      case 'open-file': {
        if (typeof cmd.path != 'string')
          return cliFail(cmd.id, 'cli_invalid_command', 'open-file needs a string path')
        return semantic(cmd, common, 'open-file', {
          path: 'string',
          line: 'int',
          col: 'int',
          open_in: 'string',
          orientation: 'string',
          create: 'bool',
        })
      }
      case 'open-dir':
        return semantic(cmd, common, 'open-dir', {
          path: 'string',
          open_in: 'string',
          orientation: 'string',
          show_hidden: 'bool',
          show_backups: 'bool',
        })
      case 'goto-home': {
        const bad = unknownField(cmd, [ 'replace', 'open_in' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'goto-home does not accept field: ' + bad)
        return semantic(cmd, common, 'goto-home', {
          replace: 'bool',
          open_in: 'string',
        })
      }
      case 'goto-definition': {
        const bad = unknownField(cmd, [])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'goto-definition does not accept field: ' + bad)
        return semantic(cmd, common, 'goto-definition', {})
      }
      case 'symbol-at-point': {
        const bad = unknownField(cmd, [ 'view', 'path', 'line', 'col',
          'content_revision', 'limit', 'max_results', 'timeout_ms' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'symbol-at-point does not accept field: ' + bad)
        return semantic(cmd, common, 'symbol-at-point', {
          view: 'string',
          path: 'string',
          line: 'int',
          col: 'int',
          content_revision: 'int',
          limit: 'int',
          max_results: 'int',
          timeout_ms: 'int',
        }, false)
      }
      case 'definition': {
        const bad = unknownField(cmd, [ 'symbol', 'view', 'path', 'line',
          'col', 'content_revision', 'limit', 'max_results', 'timeout_ms',
          'open', 'open_in', 'orientation', 'candidate_id' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'definition does not accept field: ' + bad)
        return semantic(cmd, common, 'definition', {
          symbol: 'string',
          view: 'string',
          path: 'string',
          line: 'int',
          col: 'int',
          content_revision: 'int',
          limit: 'int',
          max_results: 'int',
          timeout_ms: 'int',
          open: 'bool',
          open_in: 'string',
          orientation: 'string',
          candidate_id: 'string',
        }, false)
      }
      case 'references': {
        const bad = unknownField(cmd, [ 'symbol', 'view', 'path', 'line',
          'col', 'content_revision', 'include_declaration', 'limit',
          'max_results', 'timeout_ms' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'references does not accept field: ' + bad)
        return semantic(cmd, common, 'references', {
          symbol: 'string',
          view: 'string',
          path: 'string',
          line: 'int',
          col: 'int',
          content_revision: 'int',
          include_declaration: 'bool',
          limit: 'int',
          max_results: 'int',
          timeout_ms: 'int',
        }, false)
      }
      case 'workspace-symbol': {
        const bad = unknownField(cmd, [ 'query', 'kind', 'root_id', 'scope',
          'limit', 'max_results', 'timeout_ms' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'workspace-symbol does not accept field: ' + bad)
        const typeErr = validateFieldTypes(cmd, {
          query: 'string',
          kind: 'string_or_string_array',
          root_id: 'string',
          scope: 'string',
          limit: 'int',
          max_results: 'int',
          timeout_ms: 'int',
        }, 'workspace-symbol')

        if (typeErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', typeErr)
        return semantic(cmd, common, 'workspace-symbol', {
          query: 'string',
          kind: 'string_or_string_array',
          root_id: 'string',
          scope: 'string',
          limit: 'int',
          max_results: 'int',
          timeout_ms: 'int',
        }, false)
      }
      case 'symbol-cancel': {
        const bad = unknownField(cmd, [ 'query_id', 'request_id' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'symbol-cancel does not accept field: ' + bad)
        return semantic(cmd, common, 'symbol-cancel', {
          query_id: 'string',
          request_id: 'string_or_int',
        }, false)
      }
      case 'dir':
        return semantic(cmd, common, 'dir', {
          action: 'string',
          view: 'string',
          pane: 'string',
          delta: 'int',
          index: 'int',
          row: 'int',
          value: 'string',
          path: 'string',
          name: 'string',
          from: 'string',
          to: 'string',
          content: 'string',
          mode: 'string',
          target: 'string',
          link: 'string',
          dest: 'string',
          destination: 'string',
          source: 'string',
          recursive: 'bool',
          open_in: 'string',
          orientation: 'string',
          toggle: 'bool',
          show_hidden: 'bool',
          show_backups: 'bool',
        })
      case 'focus': {
        if (cmd.view === undefined && cmd.session === undefined &&
            cmd.path === undefined && cmd.dir === undefined &&
            cmd.pane === undefined)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'focus needs view, session, path, dir, or pane')
        return semantic(cmd, common, 'focus', {
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
          pane: 'string',
        })
      }
      case 'bury':
        return semantic(cmd, common, 'bury', {
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
        })
      case 'tab': {
        const bad = unknownField(cmd, [ 'action', 'view', 'session', 'path',
                                        'dir', 'pane', 'tab_index' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'tab does not accept field: ' + bad)
        const tabErr = checkNonNegIntField(cmd, 'tab_index', 'tab')

        if (tabErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', tabErr)
        return semantic(cmd, common, 'tab', {
          action: 'string',
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
          pane: 'string',
          tab_index: 'int',
        })
      }
      case 'pane': {
        const bad = unknownField(cmd, [ 'action', 'orientation', 'split',
                                        'edge', 'ratio', 'delta', 'view',
                                        'session', 'path', 'dir', 'pane' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'pane does not accept field: ' + bad)
        return semantic(cmd, common, 'pane', {
          action: 'string',
          orientation: 'string',
          split: 'string',
          edge: 'string',
          ratio: 'number',
          delta: 'number',
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
          pane: 'string',
        })
      }
      case 'history':
        return semantic(cmd, common, 'history', {
          action: 'string',
          pane: 'string',
        })
      case 'view-scroll':
        return semantic(cmd, common, 'view-scroll', {
          pane: 'string',
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
          x: 'int',
          y: 'int',
          dx: 'int',
          dy: 'int',
        })
      case 'view-range': {
        const bad = unknownField(cmd, [ 'view', 'session', 'path', 'dir',
                                        'start_line', 'count' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'view-range does not accept field: ' + bad)
        const typeErr = validateFieldTypes(cmd, {
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
          start_line: 'int',
          count: 'int',
        }, 'view-range')

        if (typeErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', typeErr)
        const startErr = checkNonNegIntField(cmd, 'start_line', 'view-range')

        if (startErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', startErr)
        if (cmd.count !== undefined &&
            (typeof cmd.count != 'number' || Number.isSafeInteger(cmd.count) == false ||
             cmd.count < 1))
          return cliFail(cmd.id, 'cli_invalid_command',
                         'view-range.count must be a positive integer')
        return semantic(cmd, common, 'view-range', {
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
          start_line: 'int',
          count: 'int',
        }, false)
      }
      case 'view-point': {
        const bad = unknownField(cmd, [ 'view', 'session', 'path', 'dir',
                                        'line', 'col' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'view-point does not accept field: ' + bad)
        const typeErr = validateFieldTypes(cmd, {
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
          line: 'int',
          col: 'int',
        }, 'view-point')

        if (typeErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', typeErr)
        if (cmd.line === undefined)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'view-point needs a non-negative integer line')
        const lineErr = checkNonNegIntField(cmd, 'line', 'view-point', 1073741824)

        if (lineErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', lineErr)
        const colErr = checkNonNegIntField(cmd, 'col', 'view-point', 1073741824)

        if (colErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', colErr)
        return semantic(cmd, common, 'view-point', {
          view: 'string',
          session: 'string',
          path: 'string',
          dir: 'string',
          line: 'int',
          col: 'int',
        }, false)
      }
      case 'attention':
        return semantic(cmd, common, 'attention', {
          action: 'string',
          index: 'int',
          attention_id: 'string',
          kind: 'string',
        })
      case 'code-prompt': {
        if (typeof cmd.text != 'string')
          return cliFail(cmd.id, 'cli_invalid_command', 'code-prompt needs a string text')
        return semantic(cmd, common, 'code-prompt', {
          session: 'string',
          text: 'string',
        })
      }
      case 'code-steer': {
        if (typeof cmd.text != 'string')
          return cliFail(cmd.id, 'cli_invalid_command', 'code-steer needs a string text')
        return semantic(cmd, common, 'code-steer', {
          session: 'string',
          text: 'string',
        })
      }
      case 'code-interrupt':
        return semantic(cmd, common, 'code-interrupt', {
          session: 'string',
        })
      case 'code-permission':
        return semantic(cmd, common, 'code-permission', {
          session: 'string',
          request_id: 'string',
          decision: 'string',
        })
      case 'code-question':
        return semantic(cmd, common, 'code-question', {
          session: 'string',
          form_id: 'string',
          answer: 'object',
          cancel: 'bool',
        })
      case 'code-session': {
        const bad = unknownField(cmd, [ 'action', 'title', 'agent', 'parent',
                                        'model', 'provider', 'provider_id',
                                        'providerID', 'variant', 'session',
                                        'session_id', 'adapter', 'adapter_id' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'code-session does not accept field: ' + bad)
        const typeErr = validateFieldTypes(cmd, {
          action: 'string',
          title: 'string',
          agent: 'string',
          parent: 'string',
          model: 'string',
          provider: 'string',
          provider_id: 'string',
          providerID: 'string',
          variant: 'string',
          session: 'string',
          session_id: 'string',
          adapter: 'string',
          adapter_id: 'string',
        }, 'code-session')

        if (typeErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', typeErr)
        const sessionAlias = aliasField(cmd, [ 'session', 'session_id' ],
                                        'code-session')

        if (sessionAlias.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', sessionAlias.error)
        const adapterAlias = aliasField(cmd, [ 'adapter', 'adapter_id' ],
                                        'code-session')

        if (adapterAlias.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', adapterAlias.error)
        const providerAlias = aliasField(cmd,
          [ 'provider', 'provider_id', 'providerID' ], 'code-session')

        if (providerAlias.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', providerAlias.error)
        const req = { ...common, op: 'code-session',
                      base_seq: baseSeqFor(cmd) }

        for (const key of [ 'action', 'title', 'agent', 'parent', 'model',
                            'variant' ]) {
          if (cmd[ key ] !== undefined)
            req[ key ] = cmd[ key ]
        }
        if (providerAlias.present)
          req.provider = providerAlias.value
        if (sessionAlias.present)
          req.session = sessionAlias.value
        if (adapterAlias.present)
          req.adapter = adapterAlias.value
        return send(req)
      }
      case 'code-row': {
        const bad = unknownField(cmd, [ 'action', 'session', 'view', 'row_id',
                                        'index', 'delta', 'action_index' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'code-row does not accept field: ' + bad)
        const typeErr = validateFieldTypes(cmd, {
          action: 'string',
          session: 'string',
          view: 'string',
          row_id: 'string',
          index: 'int',
          delta: 'int',
          action_index: 'int',
        }, 'code-row')

        if (typeErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', typeErr)
        if (cmd.action_index !== undefined) {
          if (cmd.action_index < 0)
            return cliFail(cmd.id, 'cli_invalid_command',
                           'code-row.action_index must be a non-negative integer')
          const action = cmd.action === undefined ? 'move' : cmd.action

          if (action != 'activate')
            return cliFail(cmd.id, 'cli_invalid_command',
                           'code-row.action_index is only valid with activate')
        }
        return semantic(cmd, common, 'code-row', {
          action: 'string',
          session: 'string',
          view: 'string',
          row_id: 'string',
          index: 'int',
          delta: 'int',
          action_index: 'int',
        })
      }
      case 'code-config': {
        const bad = unknownField(cmd, [ 'action', 'kind', 'item', 'catalog',
                                        'session', 'view', 'adapter',
                                        'adapter_id', 'agent', 'model',
                                        'provider', 'provider_id', 'providerID',
                                        'variant' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'code-config does not accept field: ' + bad)
        const typeErr = validateFieldTypes(cmd, {
          action: 'string',
          kind: 'string',
          item: 'string',
          catalog: 'string',
          session: 'string',
          view: 'string',
          adapter: 'string',
          adapter_id: 'string',
          agent: 'string',
          model: 'string',
          provider: 'string',
          provider_id: 'string',
          providerID: 'string',
          variant: 'string',
        }, 'code-config')

        if (typeErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', typeErr)
        const kindAlias = aliasField(cmd, [ 'kind', 'item', 'catalog' ],
                                     'code-config')

        if (kindAlias.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', kindAlias.error)
        const adapterAlias = aliasField(cmd, [ 'adapter', 'adapter_id' ],
                                        'code-config')

        if (adapterAlias.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', adapterAlias.error)
        const providerAlias = aliasField(cmd,
          [ 'provider', 'provider_id', 'providerID' ], 'code-config')

        if (providerAlias.error != null)
          return cliFail(cmd.id, 'cli_invalid_command', providerAlias.error)
        const action = cmd.action === undefined ? 'list' : cmd.action
        const withBase = action == 'agent' || action == 'model'
        const req = { ...common, op: 'code-config' }

        if (cmd.action !== undefined)
          req.action = cmd.action
        if (kindAlias.present)
          req.kind = kindAlias.value
        for (const key of [ 'session', 'view', 'agent', 'model' ]) {
          if (cmd[ key ] !== undefined)
            req[ key ] = cmd[ key ]
        }
        // PROTOCOL: an empty variant clears the selected variant; the service's
        // model switch clears variant when it is absent.
        if (cmd.variant !== undefined && cmd.variant != '')
          req.variant = cmd.variant
        if (adapterAlias.present)
          req.adapter = adapterAlias.value
        if (providerAlias.present)
          req.provider = providerAlias.value
        if (withBase)
          req.base_seq = baseSeqFor(cmd)
        return send(req)
      }
      case 'code-mounts': {
        const bad = unknownField(cmd, [ 'work' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'code-mounts does not accept field: ' + bad)
        return semantic(cmd, common, 'code-mounts', {
          work: 'string',
        }, false)
      }
      case 'shell-run':
        return semantic(cmd, common, 'shell-run', {
          action: 'string',
          view: 'string',
          surface: 'string',
          command: 'string',
          command_source: 'string',
          line: 'int',
          col: 'int',
          start_line: 'int',
          end_line: 'int',
          cwd: 'string',
          timeout_ms: 'int',
        })
      case 'shell-interrupt':
        return semantic(cmd, common, 'shell-interrupt', {
          view: 'string',
        })
      case 'shell-open':
        return semantic(cmd, common, 'shell-open', {})
      case 'shell-input':
        return semantic(cmd, common, 'shell-input', {
          action: 'string',
          direction: 'string',
          view: 'string',
          input: 'string',
        })
      case 'shell-error':
        return semantic(cmd, common, 'shell-error', {
          action: 'string',
          view: 'string',
          line: 'int',
        })
      case 'workspace-search':
        return semantic(cmd, common, 'workspace-search', {
          query: 'string',
          pattern: 'string',
          path: 'string',
          prefix: 'string',
          subdir: 'string',
          regex: 'bool',
          mode: 'string',
          case_sensitive: 'bool',
          ignore_case: 'bool',
          max_results: 'int',
          limit: 'int',
          timeout_ms: 'int',
        }, false)
      case 'workspace-search-cancel':
        return semantic(cmd, common, 'workspace-search-cancel', {
          search_id: 'string',
          request_id: 'string',
        }, false)
      case 'man':
        return semantic(cmd, common, 'man', {
          page: 'string',
          section: 'string_or_int',
          timeout_ms: 'int',
        }, false)
      case 'man-cancel':
        return semantic(cmd, common, 'man-cancel', {
          man_id: 'string',
          request_id: 'string',
        }, false)
      case 'top': {
        const bad = unknownField(cmd, [ 'open_in', 'orientation' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'top does not accept field: ' + bad)
        const typeErr = validateFieldTypes(cmd, {
          open_in: 'string',
          orientation: 'string',
        }, 'top')

        if (typeErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', typeErr)
        return semantic(cmd, common, 'top', {
          open_in: 'string',
          orientation: 'string',
        })
      }
      case 'processes': {
        if (typeof cmd.action != 'string' || cmd.action == '')
          return cliFail(cmd.id, 'cli_invalid_command',
                         'processes needs a string action')
        const action = cmd.action

        if (Object.prototype.hasOwnProperty.call(PROCESSES_ACTIONS, action) == false)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'processes.action must be sort, filter, clear-filter, ' +
                         'move, select, scroll, refresh, tick, toggle-pause, or close')
        const spec = PROCESSES_ACTIONS[ action ]
        const allowed = [ 'action', 'view' ].concat(Object.keys(spec.fields))
        const bad = unknownField(cmd, allowed)

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'processes does not accept field: ' + bad)
        const typeSpec = { action: 'string', view: 'string', ...spec.fields }
        const typeErr = validateFieldTypes(cmd, typeSpec, 'processes')

        if (typeErr != null)
          return cliFail(cmd.id, 'cli_invalid_command', typeErr)
        for (const key of spec.required || []) {
          if (cmd[ key ] === undefined)
            return cliFail(cmd.id, 'cli_invalid_command',
                           'processes ' + action + ' needs a string ' + key)
        }
        if (action == 'move' || action == 'select') {
          const idxErr = checkNonNegIntField(cmd, 'index', 'processes')

          if (idxErr != null)
            return cliFail(cmd.id, 'cli_invalid_command', idxErr)
          const rowErr = checkNonNegIntField(cmd, 'row', 'processes')

          if (rowErr != null)
            return cliFail(cmd.id, 'cli_invalid_command', rowErr)
        }
        if (action == 'scroll') {
          const yErr = checkNonNegIntField(cmd, 'y', 'processes')

          if (yErr != null)
            return cliFail(cmd.id, 'cli_invalid_command', yErr)
        }
        return semantic(cmd, common, 'processes', typeSpec, spec.mutating)
      }
      case 'subscribe':
        return semantic(cmd, common, 'subscribe', {
          since_seq: 'int',
        }, false)
      case 'lifecycle': {
        const bad = unknownField(cmd, [ 'action' ])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'lifecycle does not accept field: ' + bad)
        if (cmd.action !== undefined && typeof cmd.action != 'string')
          return cliFail(cmd.id, 'cli_invalid_command',
                         'lifecycle.action must be a string')
        const req = { ...common, op: 'lifecycle' }

        if (cmd.action !== undefined)
          req.action = cmd.action
        const res = await send(req)

        if (res.ok === true && cmd.action === 'quit')
          stop = true
        return res
      }
      case 'restore-save': {
        const bad = unknownField(cmd, [])

        if (bad != null)
          return cliFail(cmd.id, 'cli_invalid_command',
                         'restore-save does not accept field: ' + bad)
        return send({ ...common, op: 'restore-save' })
      }
      case 'quit': {
        const res = await applyEvent(cmd, [ 'command', 'quit' ], baseSeqFor(cmd))

        markResponse(res)
        writeJson(res)
        if (res.ok)
          stop = true
        return res
      }
      case 'raw': {
        if (!isValidObject(cmd.request))
          return cliFail(cmd.id, 'cli_invalid_command', 'raw needs a request object')
        const req = { ...cmd.request }

        if (req.id === undefined && cmd.id !== undefined)
          req.id = cmd.id
        const res = await session.request(req)

        if (res.ok !== true)
          hadServiceError = true
        if (cmd.track === true && res.ok === true && typeof res.seq == 'number')
          lastSeq = res.seq
        writeJson(res)
        return res
      }
      default:
        return cliFail(cmd.id, 'cli_unknown_op', 'unknown command op: ' + op)
      }
    }

    function eventsHasInvalid(events) {
      for (const e of events) {
        if (!isEventArray(e))
          return true
      }
      return false
    }

    const input = opts.script == '-' ? Process.stdin : Fs.createReadStream(opts.script)
    const rl = Readline.createInterface({ input, crlfDelay: Infinity })

    for await (const line of rl) {
      if (stop)
        break
      if (line.trim() == '')
        continue
      let cmd

      try {
        cmd = JSON.parse(line)
      }
      catch (err) {
        cliFail(null, 'cli_invalid_json', 'invalid JSON command line: ' + err.message)
        continue
      }
      try {
        await handleCommand(cmd)
        if (stop)
          break
      }
      catch (err) {
        hadTransportError = true
        const id = isValidObject(cmd) && cmd.id !== undefined ? cmd.id : null

        writeJson(cliError(lastSeq, id, 'cli_transport', String(err && err.message || err)))
        break
      }
    }
    rl.close()
    if (stop && input === Process.stdin && typeof Process.stdin.destroy == 'function')
      Process.stdin.destroy()
    if (input !== Process.stdin && typeof input.destroy == 'function')
      input.destroy()
  }
  catch (err) {
    hadTransportError = true
    writeJson(cliError(lastSeq, null, 'cli_transport', String(err && err.message || err)))
  }

  let exited

  try {
    exited = await session.close()
  }
  catch (err) {
    hadTransportError = true
    writeJson(cliError(lastSeq, null, 'cli_transport', 'close failed: ' + err.message))
  }
  if (exited && exited.stderr && exited.stderr.trim() != '')
    Process.stderr.write(exited.stderr)
  if (exited && (exited.code !== 0 || exited.timedOut)) {
    const transportFailedBeforeExit = hadTransportError

    hadTransportError = true
    if (exited.timedOut) {
      if (!transportFailedBeforeExit)
        writeJson(cliError(lastSeq, null, 'cli_timeout', 'service did not exit after EOF'))
    }
    else if (!transportFailedBeforeExit)
      writeJson(cliError(lastSeq, null, 'cli_transport',
                         'service exited with code ' + exited.code))
  }

  Process.exitCode = hadTransportError ? 5
    : hadCliError ? 4
    : hadServiceError ? 3
    : 0
}

await main()
