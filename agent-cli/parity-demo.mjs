#!/usr/bin/env node

// Repeatable focused proof for the newer context-service ops exposed as
// semantic agent-cli commands: code-config, code-session model/attach,
// code-row action_index, save-all, close-buffer, view-range/view-point,
// goto-home/goto-definition, lifecycle, and restore-save. Uses the real
// stdio service with the deterministic opencode fixture plus a command-role
// socket runtime for lifecycle/restore-save; no network or Docker needed.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const cliPath = Path.join(scriptDir, 'agent-cli.mjs')
const wrapper = Path.resolve(scriptDir, '..', 'logic-go', 'trich-service')
const fixturePath = Path.resolve(scriptDir, '..', 'logic-go', 'fixtures',
                                 'opencode-session.events.jsonl')
const procBasicFixture = Path.resolve(scriptDir, '..', 'logic-go', 'fixtures',
                                      'procfs', 'basic')
const procTrickyFixture = Path.resolve(scriptDir, '..', 'logic-go', 'fixtures',
                                       'procfs', 'tricky')
const procSecret = 'TRICH_SECRET_SHOULD_NOT_BE_READ'
const builtBin = Path.resolve(scriptDir, '..', 'logic-go', '.build', 'trich-service')

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (cond == false)
    fail(message)
}

function nowMs() {
  return Number(Process.hrtime.bigint() / 1000000n)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function writeFile(work, name, text) {
  const full = Path.join(work, name)

  Fs.mkdirSync(Path.dirname(full), { recursive: true })
  Fs.writeFileSync(full, text, 'utf8')
}

function readFile(work, name) {
  return Fs.readFileSync(Path.join(work, name), 'utf8')
}

function binArgs(work, session, contextId, extra = []) {
  const args = [
    '--work', work,
    '--session', session,
    '--context-id', contextId,
    '--dir-watch-interval', '0',
    ...extra,
  ]

  if (Fs.existsSync(builtBin))
    args.push('--bin', builtBin)
  return args
}

function runCliSync(args, scriptText, env = Process.env) {
  const r = spawnSync(Process.execPath, [ cliPath, ...args ], {
    input: scriptText,
    encoding: 'utf8',
    env,
    timeout: 30000,
  })

  if (r.error)
    fail('agent-cli spawn failed: ' + r.error.message)
  const lines = r.stdout.trim() == '' ? []
    : r.stdout.trim().split('\n').map(l => JSON.parse(l))

  return { status: r.status, stdout: r.stdout, stderr: r.stderr, lines }
}

async function waitForFile(path, timeoutMs = 30000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    if (Fs.existsSync(path))
      return
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

class InteractiveCli {
  constructor(args, env = Process.env) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.child = spawn(Process.execPath, [ cliPath, ...args ], {
      stdio: [ 'pipe', 'pipe', 'pipe' ],
      env,
    })
    this.exitInfo = null
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exitInfo = { code, signal, stderr: this.stderr }
        for (const w of this.waiters.splice(0)) {
          clearTimeout(w.timer)
          w.reject(new Error('CLI exited before output: code=' + code +
                             ' signal=' + signal + ' stderr=' + this.stderr.trim()))
        }
        resolve(this.exitInfo)
      })
    })
    this.child.stdin.on('error', () => {})
    this.child.stdout.setEncoding('utf8')
    this.child.stdout.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw == '')
          continue
        const value = JSON.parse(raw)

        this.lines.push(value)
        const w = this.waiters.shift()

        if (w) {
          clearTimeout(w.timer)
          w.resolve(value)
        }
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', chunk => {
      if (this.stderr.length < 65536)
        this.stderr += chunk
    })
  }

  send(cmd, label) {
    if (this.exitInfo)
      return Promise.reject(new Error('CLI already exited'))
    this.child.stdin.write(JSON.stringify(cmd) + '\n')
    return new Promise((resolve, reject) => {
      const w = {
        resolve,
        reject,
        timer: setTimeout(() => reject(new Error('timeout waiting for ' +
                                                 (label || JSON.stringify(cmd)))),
                          15000),
      }

      this.waiters.push(w)
    })
  }

  async endInput() {
    this.child.stdin.end()
    return this.exitPromise
  }
}

function findView(view, viewId) {
  if (view == null || Array.isArray(view.views) == false)
    return null
  return view.views.find(v => v.id == viewId) || null
}

function findEditView(view, name) {
  if (view == null || Array.isArray(view.views) == false)
    return null
  return view.views.find(v => v.kind == 'editable' && v.buffer &&
                             v.buffer.name == name) || null
}

function findSessionView(view, sessionId) {
  if (view == null || Array.isArray(view.views) == false)
    return null
  return view.views.find(v => v.kind == 'external-stream' && v.external &&
                             v.external.session_id == sessionId) || null
}

function assertNoLeaks(text, secret, label) {
  check(text.includes(secret) == false,
        label + ' leaked secret/path: ' + secret)
}

async function scenarioStdioFixture(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'parity-work')
  const outside = Path.join(tempRoot, 'parity-outside')
  const parserText = Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1))
    .join('\n') + '\n'

  Fs.mkdirSync(work, { recursive: true })
  Fs.mkdirSync(outside, { recursive: true })
  writeFile(outside, 'secret.txt', 'OUTSIDE_SECRET_PARITY\n')
  writeFile(work, 'a.txt', 'alpha\n')
  writeFile(work, 'tab.txt', 'ab\n\tcd\nxy\n')
  writeFile(work, 'sa1.txt', 'one\n')
  writeFile(work, 'sa2.txt', 'two\n')
  writeFile(work, 'cb1.txt', 'cb1\n')
  writeFile(work, 'cb2.txt', 'cb2\n')
  writeFile(work, 'sub/inner.txt', 'inner\n')
  writeFile(work, 'parser.go', parserText)
  writeFile(work, 'src/a.go', 'package main\n\nfunc alpha() {\n}\n')
  writeFile(work, 'use.txt', 'alpha\n')
  writeFile(work, 'use3.txt', 'notinmap\n')
  writeFile(work, 'use4.txt', '()\n')
  writeFile(work, 'use5.txt', 'escapeMe\n')
  writeFile(work, 'TAGS.mjs', `export let tags = [
{"_type": "tag", "name": "alpha", "path": "src/a.go", "pattern": "/^func alpha() {$/", "kind": "function"},
{"_type": "tag", "name": "escapeMe", "path": "C:secret.txt", "pattern": "/^OUTSIDE_SECRET_PARITY$/", "kind": "variable"},
]
`)

  const cli = new InteractiveCli(binArgs(work, 'ses_parity', 'ctx-parity',
                                          [ '--opencode-fixture', fixturePath ]))
  const secrets = [
    'SECRET_PROVIDER_A', 'SECRET_PROVIDER_B', 'SECRET_ADAPTER_A',
    'SECRET_ADAPTER_B', 'SECRET_SESSION_A',
    'SECRET_SESSION_B', 'SECRET_CONTAINER', 'SECRET_FIELD_LOCAL',
    'SECRET_GOTO_PATH', 'SECRET_LIFECYCLE', 'SECRET_RESTORE_PATH',
    'OUTSIDE_SECRET_PARITY',
  ]
  const actor = 'agent:ses_parity'
  let seq = 0

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    return res
  }

  function expectCliError(r, label) {
    check(r.ok == false && r.type == 'cli_error' &&
          r.code == 'cli_invalid_command' && r.seq == seq,
          label + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok == true && r.context.id == 'ctx-parity' && r.context.role == 'edit',
        'hello mismatch')
  for (const cap of [ 'code-config', 'save-all', 'close-buffer', 'view-range',
                      'view-point', 'restore', 'lifecycle' ]) {
    check(r.capabilities.includes(cap), 'hello missing capability ' + cap)
  }
  seq = r.seq

  // ---- code-config: list/status/agent/model, aliases, conflicts ----
  r = await step({ op: 'code-config' }, 'code-config list default')
  check(r.ok == true && r.action == 'list' && r.kind == 'all' &&
        r.adapter == 'fake-opencode' && typeof r.adapter_id == 'string' &&
        Array.isArray(r.agents) && r.agents.length == 4 &&
        Array.isArray(r.models) && r.models.length == 2 &&
        r.seq == seq && r.audit && r.audit.actor == actor,
        'code-config list default mismatch: ' + JSON.stringify(r).slice(0, 400))
  const adapterId = r.adapter_id

  r = await step({ op: 'code-config', action: 'list', catalog: 'agents' },
                 'code-config list catalog agents alias')
  check(r.ok == true && r.action == 'list' && r.kind == 'agents' &&
        Array.isArray(r.agents) && r.models === undefined && r.seq == seq,
        'code-config list catalog alias mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'code-config', action: 'list', item: 'models' },
                 'code-config list item models alias')
  check(r.ok == true && r.action == 'list' && r.kind == 'models' &&
        Array.isArray(r.models) && r.agents === undefined && r.seq == seq,
        'code-config list item alias mismatch: ' + JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'code-config', action: 'list', kind: 'agents',
                   catalog: 'models' }, 'code-config kind alias conflict')
  expectCliError(r, 'code-config kind alias conflict')
  r = await step({ op: 'code-config', action: 'model', model: 'gpt-5',
                   provider: 'SECRET_PROVIDER_A',
                   provider_id: 'SECRET_PROVIDER_B' },
                 'code-config provider alias conflict')
  expectCliError(r, 'code-config provider alias conflict')
  r = await step({ op: 'code-config', action: 'list',
                   adapter: 'SECRET_ADAPTER_A',
                   adapter_id: 'SECRET_ADAPTER_B' },
                 'code-config adapter alias conflict')
  expectCliError(r, 'code-config adapter alias conflict')
  for (const [ label, cmd ] of [
    [ 'code-config bad action type', { op: 'code-config', action: 5 } ],
    [ 'code-config bad model type', { op: 'code-config', action: 'model',
                                      model: {} } ],
    [ 'code-config unknown field', { op: 'code-config',
                                     bogus: 'SECRET_FIELD_LOCAL' } ],
  ]) {
    r = await step(cmd, label)
    expectCliError(r, label)
  }

  r = await step({ op: 'code-config', action: 'status',
                   session: 'ses_main' }, 'code-config status ses_main')
  check(r.ok == true && r.action == 'status' && r.session_id == 'ses_main' &&
        typeof r.view_id == 'string' && r.agent == 'build' &&
        r.adapter == 'fake-opencode' && r.seq == seq,
        'code-config status mismatch: ' + JSON.stringify(r).slice(0, 400))

  r = await step({ op: 'code-config', action: 'agent', agent: 'planner',
                   session: 'ses_main' }, 'code-config switch agent')
  check(r.ok == true && r.agent == 'planner' && r.session_id == 'ses_main' &&
        r.seq == seq + 1 && r.view && r.view_id && r.audit &&
        r.audit.actor == actor,
        'code-config agent switch mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq

  r = await step({ op: 'code-config', action: 'agent', agent: 'missing_agent',
                   session: 'ses_main' }, 'code-config unknown agent')
  check(r.ok == false && r.code == 'agent_not_found' && r.seq == seq,
        'code-config unknown agent mismatch: ' + JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'code-config', action: 'model',
                   model: 'claude-sonnet-4', provider_id: 'anthropic',
                   variant: 'high', session: 'ses_main' },
                 'code-config switch model provider_id alias')
  check(r.ok == true && r.model == 'claude-sonnet-4' &&
        r.provider == 'anthropic' && r.variant == 'high' &&
        r.seq == seq + 1 && r.view && r.audit && r.audit.actor == actor,
        'code-config model switch mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq
  r = await step({ op: 'code-config', action: 'model', model: 'gpt-5',
                   providerID: 'openai', variant: 'low',
                   session: 'ses_main' },
                 'code-config switch model providerID alias')
  check(r.ok == true && r.model == 'gpt-5' && r.provider == 'openai' &&
        r.variant == 'low' && r.seq == seq + 1,
        'code-config model providerID mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'code-config', action: 'model',
                   model: 'claude-sonnet-4', variant: 'high',
                   session: 'ses_main' }, 'code-config model inferred provider')
  check(r.ok == true && r.model == 'claude-sonnet-4' &&
        r.provider == 'anthropic' && r.variant == 'high' && r.seq == seq + 1,
        'code-config inferred provider mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'code-config', action: 'model',
                   model: 'claude-sonnet-4', variant: '',
                   session: 'ses_main' }, 'code-config clear variant')
  check(r.ok == true && r.model == 'claude-sonnet-4' &&
        r.variant == '' && r.seq == seq + 1,
        'code-config clear variant mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq

  r = await step({ op: 'code-config', action: 'model',
                   model: 'no-such-model', session: 'ses_main' },
                 'code-config unknown model')
  check(r.ok == false && r.code == 'model_not_found' && r.seq == seq,
        'code-config unknown model mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'code-config', action: 'model', model: 'gpt-5',
                   provider: 'openai', variant: 'bogus',
                   session: 'ses_main' }, 'code-config bad variant')
  check(r.ok == false && r.code == 'variant_unsupported' && r.seq == seq,
        'code-config bad variant mismatch: ' + JSON.stringify(r).slice(0, 300))

  // list/status send no base_seq; mutating agent/model do.
  r = await step({ op: 'open-file', path: 'a.txt' }, 'open a.txt for stale')
  check(r.ok == true, 'open a.txt failed')
  seq = r.seq
  r = await step({ op: 'raw', request: { op: 'apply', event: [ 'type', 'W' ],
                                         base_seq: seq, source: 'window',
                                         actor: 'window' } }, 'raw window edit 1')
  check(r.ok == true && r.seq == seq + 1, 'raw window edit 1 mismatch')
  let currentSeq = r.seq

  r = await step({ op: 'code-config', action: 'list' }, 'code-config list stale seq')
  check(r.ok == true && r.seq == currentSeq,
        'code-config list should not send base_seq: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'raw', request: { op: 'apply', event: [ 'type', 'X' ],
                                         base_seq: currentSeq, source: 'window',
                                         actor: 'window' } }, 'raw window edit 2')
  check(r.ok == true && r.seq == currentSeq + 1, 'raw window edit 2 mismatch')
  currentSeq = r.seq
  r = await step({ op: 'code-config', action: 'status',
                   session: 'ses_main' }, 'code-config status stale seq')
  check(r.ok == true && r.seq == currentSeq,
        'code-config status should not send base_seq: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'raw', request: { op: 'apply', event: [ 'type', 'Y' ],
                                         base_seq: currentSeq, source: 'window',
                                         actor: 'window' } }, 'raw window edit 3')
  check(r.ok == true && r.seq == currentSeq + 1, 'raw window edit 3 mismatch')
  currentSeq = r.seq
  r = await step({ op: 'code-config', action: 'agent', agent: 'build',
                   session: 'ses_main' }, 'code-config stale agent conflict')
  check(r.ok == false && r.code == 'conflict' && r.base_seq == currentSeq - 1 &&
        r.current_seq == currentSeq && r.seq == currentSeq,
        'code-config stale agent conflict mismatch: ' +
        JSON.stringify(r).slice(0, 400))
  r = await step({ op: 'state' }, 're-read state after code-config conflict')
  check(r.ok == true && r.seq == currentSeq, 'state re-read mismatch')
  seq = r.seq
  r = await step({ op: 'code-config', action: 'agent', agent: 'build',
                   session: 'ses_main' }, 'code-config retry agent')
  check(r.ok == true && r.agent == 'build' && r.seq == seq + 1,
        'code-config retry agent mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'revert-buffer' }, 'revert a.txt after stale edits')
  check(r.ok == true && r.view.buffer.text == 'alpha\n' &&
        r.view.buffer.modified == false,
        'revert a.txt mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq

  // ---- code-session: create model/provider aliases + attach ----
  r = await step({ op: 'code-session', action: 'create',
                   title: 'Parity create model', agent: 'build',
                   model: 'claude-sonnet-4', provider_id: 'anthropic',
                   variant: 'high' }, 'code-session create model')
  check(r.ok == true && r.action == 'session.create' && r.created == true &&
        typeof r.session_id == 'string' && r.title == 'Parity create model' &&
        r.agent == 'build' && r.model == 'claude-sonnet-4' &&
        r.provider == 'anthropic' && r.variant == 'high' &&
        r.adapter == 'fake-opencode' && r.adapter_id == adapterId &&
        typeof r.view_id == 'string' && r.focus == r.view_id &&
        r.seq == seq + 1 && r.view,
        'code-session create model mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq
  r = await step({ op: 'code-session', action: 'create',
                   title: 'Parity create gpt', model: 'gpt-5',
                   providerID: 'openai' }, 'code-session create providerID')
  check(r.ok == true && r.created == true && r.model == 'gpt-5' &&
        r.provider == 'openai' && r.seq == seq + 1,
        'code-session create providerID mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  seq = r.seq

  r = await step({ op: 'code-session', action: 'create',
                   model: 'no-such-model' }, 'code-session unknown model')
  check(r.ok == false && r.code == 'model_not_found' && r.seq == seq,
        'code-session unknown model mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'code-session', action: 'create', model: 'gpt-5',
                   provider: 'openai', variant: 'bogus' },
                 'code-session bad variant')
  check(r.ok == false && r.code == 'variant_unsupported' && r.seq == seq,
        'code-session bad variant mismatch: ' + JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'code-session', action: 'attach',
                   session: 'ses_main' }, 'code-session attach session')
  check(r.ok == true && r.action == 'session.attach' && r.attached == true &&
        r.created == false && r.session_id == 'ses_main' &&
        r.title == 'Fix parser' && r.agent == 'build' &&
        r.adapter == 'fake-opencode' && r.adapter_id == adapterId &&
        typeof r.view_id == 'string' && r.focus == r.view_id &&
        r.seq == seq + 1 && r.view &&
        findSessionView(r.view, 'ses_main') &&
        findSessionView(r.view, 'ses_main').id == r.view_id &&
        r.audit && r.audit.actor == actor,
        'code-session attach alias mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq
  r = await step({ op: 'code-session', action: 'attach',
                   session_id: 'ses_sub', adapter_id: adapterId },
                 'code-session attach session_id/adapter_id aliases')
  check(r.ok == true && r.attached == true && r.created == false &&
        r.session_id == 'ses_sub' && r.adapter == 'fake-opencode' &&
        r.adapter_id == adapterId && r.seq == seq + 1 && r.view,
        'code-session attach session_id alias mismatch: ' +
        JSON.stringify(r).slice(0, 400))
  seq = r.seq
  r = await step({ op: 'code-session', action: 'attach',
                   session: 'ses_main', adapter: adapterId },
                 'code-session attach adapter alias')
  check(r.ok == true && r.attached == true && r.session_id == 'ses_main' &&
        r.adapter_id == adapterId && r.seq == seq + 1,
        'code-session attach adapter alias mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  seq = r.seq

  r = await step({ op: 'code-session', action: 'attach' },
                 'code-session attach missing session')
  check(r.ok == false && r.code == 'invalid_request' && r.seq == seq,
        'code-session attach missing session mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'code-session', action: 'attach',
                   session: 'ses_missing' }, 'code-session attach unknown session')
  check(r.ok == false && r.code == 'session_not_found' && r.seq == seq,
        'code-session attach unknown session mismatch: ' +
        JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'code-session', action: 'attach',
                   session: 'SECRET_SESSION_A',
                   session_id: 'SECRET_SESSION_B' },
                 'code-session session alias conflict')
  expectCliError(r, 'code-session session alias conflict')
  r = await step({ op: 'code-session', action: 'attach', session: 'ses_main',
                   adapter: 'SECRET_ADAPTER_A',
                   adapter_id: 'SECRET_ADAPTER_B' },
                 'code-session adapter alias conflict')
  expectCliError(r, 'code-session adapter alias conflict')
  r = await step({ op: 'code-session', action: 'create', model: 'gpt-5',
                   provider: 'SECRET_PROVIDER_A',
                   provider_id: 'SECRET_PROVIDER_B' },
                 'code-session provider alias conflict')
  expectCliError(r, 'code-session provider alias conflict')
  for (const [ label, cmd ] of [
    [ 'code-session bad session type', { op: 'code-session', action: 'attach',
                                         session_id: 5 } ],
    [ 'code-session bad model type', { op: 'code-session', model: {} } ],
    [ 'code-session unknown field', { op: 'code-session',
                                      container: 'SECRET_CONTAINER' } ],
  ]) {
    r = await step(cmd, label)
    expectCliError(r, label)
  }

  // Stale base_seq conflict/re-read/retry on code-session create.
  r = await step({ op: 'open-file', path: 'a.txt' }, 'open a.txt for session stale')
  check(r.ok == true, 'open a.txt for session stale failed')
  seq = r.seq
  r = await step({ op: 'raw', request: { op: 'open', path: 'a.txt',
                                         base_seq: seq, source: 'window',
                                         actor: 'window' } },
                 'raw window open stale code-session')
  check(r.ok == true && r.seq == seq + 1, 'raw window open mismatch')
  currentSeq = r.seq
  r = await step({ op: 'code-session', action: 'create',
                   title: 'Stale create' }, 'code-session stale create')
  check(r.ok == false && r.code == 'conflict' && r.base_seq == seq &&
        r.current_seq == currentSeq && r.seq == currentSeq,
        'code-session stale conflict mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'state' }, 're-read state after code-session conflict')
  check(r.ok == true && r.seq == currentSeq, 'state re-read for code-session failed')
  seq = r.seq
  r = await step({ op: 'code-session', action: 'create',
                   title: 'Retry create' }, 'code-session retry create')
  check(r.ok == true && r.created == true && r.title == 'Retry create' &&
        r.seq == seq + 1, 'code-session retry mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  seq = r.seq

  // ---- code-row action_index ----
  r = await step({ op: 'code-row', action: 'select', session: 'ses_main',
                   row_id: 'part:call_1' }, 'code-row select call_1')
  check(r.ok == true && r.row_id == 'part:call_1' && r.seq == seq + 1,
        'code-row select call_1 mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  r = await step({ op: 'code-row', action: 'activate', session: 'ses_main',
                   action_index: 0 }, 'code-row activate action_index 0')
  check(r.ok == true && r.action == 'activate' && r.row_action == 'open-file' &&
        r.path == 'parser.go' && r.line == 3 && r.col == 1 &&
        r.action_index === 0 && r.seq == seq + 1 &&
        readFile(work, 'parser.go') == parserText,
        'code-row action_index open-file mismatch: ' +
        JSON.stringify(r).slice(0, 500))
  seq = r.seq
  r = await step({ op: 'code-row', action: 'select', session: 'ses_main',
                   row_id: 'permission:perm_1' }, 'code-row select permission')
  check(r.ok == true && r.row_id == 'permission:perm_1', 'select permission failed')
  seq = r.seq
  r = await step({ op: 'code-row', action: 'activate', session: 'ses_main',
                   action_index: 0 }, 'code-row permission non-activatable')
  check(r.ok == false && r.code == 'no_row_action' && r.row_id == 'permission:perm_1' &&
        r.action_index === 0 && r.seq == seq,
        'code-row permission no_row_action mismatch: ' +
        JSON.stringify(r).slice(0, 400))
  r = await step({ op: 'code-row', action: 'select', session: 'ses_main',
                   row_id: 'part:call_1' }, 'code-row reselect call_1')
  check(r.ok == true, 'reselect call_1 failed')
  seq = r.seq
  r = await step({ op: 'code-row', action: 'activate', session: 'ses_main',
                   action_index: 99 }, 'code-row action_index out of range')
  check(r.ok == false && r.code == 'invalid_request' && r.seq == seq,
        'code-row action_index range mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'code-row', action: 'select', session: 'ses_main',
                   row_id: 'status' }, 'code-row select status row')
  check(r.ok == true && r.row_id == 'status', 'select status failed')
  seq = r.seq
  r = await step({ op: 'code-row', action: 'activate', session: 'ses_main',
                   action_index: 0 }, 'code-row status out of range')
  check(r.ok == false && r.code == 'invalid_request' && r.seq == seq,
        'code-row status out of range mismatch: ' +
        JSON.stringify(r).slice(0, 300))

  for (const [ label, cmd ] of [
    [ 'code-row negative action_index', { op: 'code-row', action: 'activate',
                                          action_index: -1 } ],
    [ 'code-row non-int action_index', { op: 'code-row', action: 'activate',
                                         action_index: '0' } ],
    [ 'code-row action_index on select', { op: 'code-row', action: 'select',
                                           index: 0, action_index: 0 } ],
    [ 'code-row action_index default move', { op: 'code-row',
                                              action_index: 0 } ],
    [ 'code-row unknown field', { op: 'code-row',
                                  bogus: 'SECRET_FIELD_LOCAL' } ],
  ]) {
    r = await step(cmd, label)
    expectCliError(r, label)
  }

  r = await step({ op: 'open-file', path: 'a.txt' }, 'open a.txt for row stale')
  check(r.ok == true, 'open a.txt for row stale failed')
  seq = r.seq
  r = await step({ op: 'raw', request: { op: 'open', path: 'a.txt',
                                         base_seq: seq, source: 'window',
                                         actor: 'window' } },
                 'raw window open stale code-row')
  check(r.ok == true && r.seq == seq + 1, 'raw window open row mismatch')
  currentSeq = r.seq
  r = await step({ op: 'code-row', action: 'activate', session: 'ses_main',
                   row_id: 'part:call_1', action_index: 0 },
                 'code-row stale action_index activate')
  check(r.ok == false && r.code == 'conflict' && r.base_seq == seq &&
        r.current_seq == currentSeq && r.seq == currentSeq,
        'code-row stale conflict mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'view' }, 're-read view after code-row conflict')
  check(r.ok == true && r.seq == currentSeq, 'view re-read code-row failed')
  seq = r.seq
  r = await step({ op: 'code-row', action: 'activate', session: 'ses_main',
                   row_id: 'part:call_1', action_index: 0 },
                 'code-row retry action_index activate')
  check(r.ok == true && r.row_action == 'open-file' &&
        r.path == 'parser.go' && r.action_index === 0 &&
        r.seq == seq + 1, 'code-row retry mismatch: ' +
        JSON.stringify(r).slice(0, 400))
  seq = r.seq

  // ---- save-all ----
  r = await step({ op: 'open-file', path: 'sa1.txt' }, 'open sa1')
  check(r.ok == true, 'open sa1 failed')
  r = await step({ op: 'key', keys: 'A->' }, 'sa1 point end')
  check(r.ok == true, 'sa1 key end failed')
  r = await step({ op: 'type', text: 'ONE\n' }, 'type sa1')
  check(r.ok == true && r.view.buffer.text == 'one\nONE\n', 'type sa1 mismatch')
  r = await step({ op: 'open-file', path: 'sa2.txt' }, 'open sa2')
  check(r.ok == true, 'open sa2 failed')
  r = await step({ op: 'key', keys: 'A->' }, 'sa2 point end')
  check(r.ok == true, 'sa2 key end failed')
  r = await step({ op: 'type', text: 'TWO\n' }, 'type sa2')
  check(r.ok == true && r.view.buffer.text == 'two\nTWO\n', 'type sa2 mismatch')
  seq = r.seq
  r = await step({ op: 'save-all' }, 'save-all two buffers')
  check(r.ok == true && r.total == 2 && r.saved == 2 && r.failed == 0 &&
        r.save_all && r.save_all.total == 2 && r.save_all.saved == 2 &&
        r.save_all.failed == 0 && r.seq == seq + 1 &&
        readFile(work, 'sa1.txt') == 'one\nONE\n' &&
        readFile(work, 'sa2.txt') == 'two\nTWO\n' &&
        r.audit && r.audit.actor == actor,
        'save-all success mismatch: ' + JSON.stringify(r).slice(0, 500))
  seq = r.seq
  r = await step({ op: 'save-all' }, 'save-all noop')
  check(r.ok == true && r.noop == true && r.total == 0 && r.saved == 0 &&
        r.failed == 0 && r.seq == seq,
        'save-all noop mismatch: ' + JSON.stringify(r).slice(0, 300))

  for (const [ label, cmd ] of [
    [ 'save-all bad overwrite type', { op: 'save-all', overwrite: 'yes' } ],
    [ 'save-all unknown field', { op: 'save-all',
                                  bogus: 'SECRET_FIELD_LOCAL' } ],
  ]) {
    r = await step(cmd, label)
    expectCliError(r, label)
  }

  r = await step({ op: 'open-file', path: 'sa1.txt' }, 'open sa1 for failure')
  check(r.ok == true, 'open sa1 failure failed')
  r = await step({ op: 'key', keys: 'A->' }, 'sa1 failure point end')
  check(r.ok == true, 'sa1 failure key end failed')
  r = await step({ op: 'type', text: 'MORE\n' }, 'type sa1 dirty')
  check(r.ok == true && r.view.buffer.text == 'one\nONE\nMORE\n',
        'type sa1 dirty mismatch')
  seq = r.seq
  Fs.writeFileSync(Path.join(work, 'sa1.txt'), 'external\n', 'utf8')
  r = await step({ op: 'save-all' }, 'save-all external change failure')
  check(r.ok == false && r.code == 'save_all_failed' && r.failed >= 1 &&
        r.save_all && r.save_all.failed == 1 &&
        r.save_all.failures.length == 1 &&
        r.save_all.failures[ 0 ].code == 'file_changed_on_disk' &&
        r.seq == seq && readFile(work, 'sa1.txt') == 'external\n',
        'save-all failure mismatch: ' + JSON.stringify(r).slice(0, 500))
  r = await step({ op: 'save-all', overwrite: true }, 'save-all overwrite')
  check(r.ok == true && r.saved == 1 && r.failed == 0 &&
        r.seq == seq + 1 &&
        readFile(work, 'sa1.txt') == 'one\nONE\nMORE\n',
        'save-all overwrite mismatch: ' + JSON.stringify(r).slice(0, 500))
  seq = r.seq

  r = await step({ op: 'open-file', path: 'sa2.txt' }, 'open sa2 stale')
  check(r.ok == true, 'open sa2 stale failed')
  r = await step({ op: 'key', keys: 'A->' }, 'sa2 stale point end')
  check(r.ok == true, 'sa2 stale key end failed')
  r = await step({ op: 'type', text: 'STALE\n' }, 'type sa2 stale')
  check(r.ok == true, 'type sa2 stale failed')
  seq = r.seq
  r = await step({ op: 'raw', request: { op: 'apply', event: [ 'type', 'W' ],
                                         base_seq: seq, source: 'window',
                                         actor: 'window' } },
                 'raw window edit save-all stale')
  check(r.ok == true && r.seq == seq + 1, 'raw window edit save-all mismatch')
  currentSeq = r.seq
  r = await step({ op: 'save-all' }, 'save-all stale conflict')
  check(r.ok == false && r.code == 'conflict' && r.base_seq == seq &&
        r.current_seq == currentSeq && r.seq == currentSeq &&
        readFile(work, 'sa2.txt') == 'two\nTWO\n',
        'save-all stale conflict mismatch: ' + JSON.stringify(r).slice(0, 400))
  r = await step({ op: 'state' }, 're-read state after save-all conflict')
  check(r.ok == true && r.seq == currentSeq, 'state re-read save-all failed')
  const sa2Expected = r.view.buffer.text

  seq = r.seq
  r = await step({ op: 'save-all' }, 'save-all retry')
  check(r.ok == true && r.saved == 1 && r.seq == seq + 1 &&
        readFile(work, 'sa2.txt') == sa2Expected,
        'save-all retry mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq

  // ---- close-buffer ----
  r = await step({ op: 'open-file', path: 'cb1.txt' }, 'open cb1')
  check(r.ok == true, 'open cb1 failed')
  const cb1View = r.view_id

  seq = r.seq
  r = await step({ op: 'open-file', path: 'cb2.txt', open_in: 'split' },
                 'open cb2 split')
  check(r.ok == true, 'open cb2 failed')
  const cb2View = r.view_id

  seq = r.seq
  r = await step({ op: 'open-dir', path: 'sub' }, 'open-dir sub')
  check(r.ok == true, 'open-dir sub failed')
  const dirView = r.view_id

  seq = r.seq
  r = await step({ op: 'close-buffer', path: 'cb1.txt' }, 'close-buffer path')
  check(r.ok == true && r.action == 'close-buffer' &&
        r.closed_view_id == cb1View && r.closed_kind == 'editable' &&
        r.closed_buffer == 'cb1.txt' && r.seq == seq + 1 &&
        readFile(work, 'cb1.txt') == 'cb1\n',
        'close-buffer path mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq
  r = await step({ op: 'close-buffer', dir: 'sub' }, 'close-buffer dir')
  check(r.ok == true && r.closed_view_id == dirView &&
        r.closed_kind == 'listing' && r.seq == seq + 1,
        'close-buffer dir mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq
  r = await step({ op: 'close-buffer', view: cb2View }, 'close-buffer view')
  check(r.ok == true && r.closed_view_id == cb2View &&
        r.closed_kind == 'editable' && r.seq == seq + 1,
        'close-buffer view mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq
  r = await step({ op: 'close-buffer', session: 'ses_main' },
                 'close-buffer session unsupported')
  check(r.ok == false && r.code == 'unsupported_view_kind' &&
        r.no_mutation == true && r.seq == seq,
        'close-buffer session unsupported mismatch: ' +
        JSON.stringify(r).slice(0, 400))
  r = await step({ op: 'close-buffer', view: 'view-999' },
                 'close-buffer missing view')
  check(r.ok == false && r.code == 'view_not_found' &&
        r.no_mutation == true && r.seq == seq,
        'close-buffer missing view mismatch: ' + JSON.stringify(r).slice(0, 300))
  for (const [ label, cmd ] of [
    [ 'close-buffer bad path type', { op: 'close-buffer', path: 5 } ],
    [ 'close-buffer unknown field', { op: 'close-buffer',
                                      bogus: 'SECRET_FIELD_LOCAL' } ],
  ]) {
    r = await step(cmd, label)
    expectCliError(r, label)
  }

  r = await step({ op: 'open-file', path: 'cb2.txt' }, 'open cb2 again')
  check(r.ok == true, 'open cb2 again failed')
  const cb2View2 = r.view_id

  seq = r.seq
  r = await step({ op: 'raw', request: { op: 'apply', event: [ 'type', 'C' ],
                                         base_seq: seq, source: 'window',
                                         actor: 'window' } },
                 'raw window edit close-buffer stale')
  check(r.ok == true && r.seq == seq + 1, 'raw window edit close-buffer mismatch')
  currentSeq = r.seq
  r = await step({ op: 'close-buffer', path: 'cb2.txt' },
                 'close-buffer stale conflict')
  check(r.ok == false && r.code == 'conflict' && r.base_seq == seq &&
        r.current_seq == currentSeq && r.seq == currentSeq,
        'close-buffer stale conflict mismatch: ' +
        JSON.stringify(r).slice(0, 400))
  r = await step({ op: 'state' }, 're-read state after close-buffer conflict')
  check(r.ok == true && r.seq == currentSeq &&
        findEditView(r.view, 'cb2.txt') != null,
        'state re-read close-buffer failed')
  seq = r.seq
  r = await step({ op: 'close-buffer', path: 'cb2.txt' },
                 'close-buffer retry path')
  check(r.ok == true && r.closed_view_id == cb2View2 &&
        r.seq == seq + 1 && readFile(work, 'cb2.txt') == 'cb2\n',
        'close-buffer retry mismatch: ' + JSON.stringify(r).slice(0, 400))
  seq = r.seq

  // ---- view-range / view-point ----
  r = await step({ op: 'open-file', path: 'tab.txt' }, 'open tab.txt')
  check(r.ok == true, 'open tab.txt failed')
  const tabView = r.view_id

  seq = r.seq
  r = await step({ op: 'view-range', view: tabView, start_line: 1,
                   count: 2 }, 'view-range')
  check(r.ok == true && r.view_id == tabView && r.start_line == 1 &&
        Array.isArray(r.lines) && r.lines[ 0 ] == '\tcd' &&
        r.lines[ 1 ] == 'xy' && r.line_count >= 3 &&
        r.content_revision !== undefined && r.limits && r.seq == seq,
        'view-range mismatch: ' + JSON.stringify(r).slice(0, 400))
  r = await step({ op: 'view-range', view: tabView }, 'view-range defaults')
  check(r.ok == true && r.start_line == 0 && r.lines[ 0 ] == 'ab' &&
        r.seq == seq, 'view-range defaults mismatch: ' +
        JSON.stringify(r).slice(0, 300))

  for (const [ label, cmd ] of [
    [ 'view-range negative start_line', { op: 'view-range',
                                         start_line: -1 } ],
    [ 'view-range zero count', { op: 'view-range', count: 0 } ],
    [ 'view-range bad start type', { op: 'view-range',
                                     start_line: '1' } ],
    [ 'view-range unknown field', { op: 'view-range',
                                    bogus: 'SECRET_FIELD_LOCAL' } ],
  ]) {
    r = await step(cmd, label)
    expectCliError(r, label)
  }

  r = await step({ op: 'view-point', view: tabView, line: 1, col: 0 },
                 'view-point col0')
  check(r.ok == true && r.view_id == tabView && r.line == 1 && r.col == 0 &&
        r.offset == 3 && r.line_start == 3 && r.line_end == 6 &&
        r.line_count >= 3 && r.seq == seq,
        'view-point col0 mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'view-point', view: tabView, line: 1, col: 1 },
                 'view-point inside tab')
  check(r.ok == true && r.offset == 3 && r.col == 1,
        'view-point inside tab mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'view-point', view: tabView, line: 1, col: 8 },
                 'view-point tab end')
  check(r.ok == true && r.offset == 4 && r.col == 8,
        'view-point tab end mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'view-point', view: tabView, line: 1, col: 999 },
                 'view-point past eol')
  check(r.ok == true && r.offset == 6 && r.col == 10,
        'view-point past eol mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'view-point', view: tabView, line: 999 },
                 'view-point past eof')
  check(r.ok == true && r.offset == 10 &&
        r.line == r.line_count - 1,
        'view-point past eof mismatch: ' + JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'open-dir', path: 'sub' }, 'open-dir for view-point')
  check(r.ok == true, 'open-dir for view-point failed')
  const dirView2 = r.view_id

  seq = r.seq
  r = await step({ op: 'view-point', view: dirView2, line: 0, col: 0 },
                 'view-point non-editable')
  check(r.ok == false && r.code == 'read_only_view' && r.seq == seq &&
        r.op == 'view-point' && r.editable == false,
        'view-point read_only_view mismatch: ' + JSON.stringify(r).slice(0, 300))

  for (const [ label, cmd ] of [
    [ 'view-point missing line', { op: 'view-point', view: tabView } ],
    [ 'view-point negative line', { op: 'view-point', view: tabView,
                                    line: -1 } ],
    [ 'view-point absurd line', { op: 'view-point', view: tabView,
                                  line: 1073741825 } ],
    [ 'view-point negative col', { op: 'view-point', view: tabView,
                                   line: 0, col: -1 } ],
    [ 'view-point absurd col', { op: 'view-point', view: tabView,
                                 line: 0, col: 1073741825 } ],
    [ 'view-point bad line type', { op: 'view-point', view: tabView,
                                    line: '0' } ],
    [ 'view-point unknown field', { op: 'view-point', view: tabView,
                                    line: 0,
                                    bogus: 'SECRET_FIELD_LOCAL' } ],
  ]) {
    r = await step(cmd, label)
    expectCliError(r, label)
  }

  // ---- goto-definition ----
  r = await step({ op: 'open-file', path: 'use.txt', line: 1, col: 1 },
                 'open use.txt')
  check(r.ok == true && r.point && r.point.offset == 0, 'open use.txt mismatch')
  seq = r.seq
  r = await step({ op: 'goto-definition' }, 'goto-definition alpha')
  check(r.ok == true && r.word == 'alpha' && r.path == 'src/a.go' &&
        r.line == 3 && r.col == 6 && r.tag && r.tag.name == 'alpha' &&
        r.point && r.point.line == 2 && r.point.col == 5 &&
        r.view && r.seq == seq + 1 && r.audit && r.audit.actor == actor,
        'goto-definition alpha mismatch: ' + JSON.stringify(r).slice(0, 500))
  seq = r.seq
  r = await step({ op: 'open-file', path: 'use3.txt', line: 1, col: 1 },
                 'open use3.txt')
  check(r.ok == true, 'open use3.txt failed')
  seq = r.seq
  r = await step({ op: 'goto-definition' }, 'goto-definition missing tag')
  check(r.ok == false && r.code == 'missing_tag' && r.word == 'notinmap' &&
        r.error == 'Missing: notinmap' && r.seq == seq,
        'goto-definition missing_tag mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'open-file', path: 'use4.txt', line: 1, col: 1 },
                 'open use4.txt')
  check(r.ok == true, 'open use4.txt failed')
  seq = r.seq
  r = await step({ op: 'goto-definition' }, 'goto-definition no word')
  check(r.ok == false && r.code == 'no_word' && r.seq == seq,
        'goto-definition no_word mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'open-file', path: 'use5.txt', line: 1, col: 1 },
                 'open use5.txt')
  check(r.ok == true, 'open use5.txt failed')
  seq = r.seq
  r = await step({ op: 'goto-definition' }, 'goto-definition invalid tag path')
  check(r.ok == false && r.code == 'tag_path_escapes' && r.seq == seq &&
        JSON.stringify(r).includes('secret.txt') == false &&
        JSON.stringify(r).includes(outside) == false,
        'goto-definition tag_path_escapes mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'open-dir', path: 'sub' }, 'open-dir goto non-editable')
  check(r.ok == true, 'open-dir goto failed')
  seq = r.seq
  r = await step({ op: 'goto-definition' }, 'goto-definition non-editable')
  check(r.ok == false && r.code == 'not_editable' && r.seq == seq,
        'goto-definition not_editable mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'goto-definition', path: 'SECRET_GOTO_PATH' },
                 'goto-definition unknown field')
  expectCliError(r, 'goto-definition unknown field')

  r = await step({ op: 'open-file', path: 'use.txt', line: 1, col: 1 },
                 'open use.txt for stale')
  check(r.ok == true, 'open use.txt stale failed')
  seq = r.seq
  r = await step({ op: 'raw', request: { op: 'apply',
                                         event: [ 'command', 'set-point', 0 ],
                                         base_seq: seq, source: 'window',
                                         actor: 'window' } },
                 'raw window set-point goto stale')
  check(r.ok == true && r.seq == seq + 1, 'raw window set-point mismatch')
  currentSeq = r.seq
  r = await step({ op: 'goto-definition' }, 'goto-definition stale conflict')
  check(r.ok == false && r.code == 'conflict' && r.base_seq == seq &&
        r.current_seq == currentSeq && r.seq == currentSeq,
        'goto-definition stale conflict mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'state' }, 're-read state after goto conflict')
  check(r.ok == true && r.seq == currentSeq, 'state re-read goto failed')
  seq = r.seq
  r = await step({ op: 'goto-definition' }, 'goto-definition retry')
  check(r.ok == true && r.word == 'alpha' && r.path == 'src/a.go' &&
        r.seq == seq + 1, 'goto-definition retry mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  seq = r.seq

  // ---- lifecycle / restore-save role and CLI validation (edit stdio) ----
  r = await step({ op: 'lifecycle' }, 'edit lifecycle status denied')
  check(r.ok == false && r.code == 'capability_denied' && r.op == 'lifecycle' &&
        r.seq == seq, 'edit lifecycle denial mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'lifecycle', action: 'quit' }, 'edit lifecycle quit denied')
  check(r.ok == false && r.code == 'capability_denied' && r.seq == seq,
        'edit lifecycle quit denial mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'restore-save' }, 'edit restore-save denied')
  check(r.ok == false && r.code == 'capability_denied' && r.op == 'restore-save' &&
        r.seq == seq, 'edit restore-save denial mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'view' }, 'view after edit denials')
  check(r.ok == true && r.seq == seq, 'view after edit denials mismatch')
  for (const [ label, cmd ] of [
    [ 'lifecycle bad action type', { op: 'lifecycle', action: 5 } ],
    [ 'lifecycle unknown field', { op: 'lifecycle',
                                   bogus: 'SECRET_LIFECYCLE' } ],
    [ 'restore-save unknown field', { op: 'restore-save',
                                      path: 'SECRET_RESTORE_PATH' } ],
  ]) {
    r = await step(cmd, label)
    expectCliError(r, label)
  }

  const exit = await cli.endInput()
  const allOutput = JSON.stringify(cli.lines) + cli.stderr

  check(exit.code === 4, 'parity stdio exit want 4 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected parity CLI stderr: ' + exit.stderr)
  for (const secret of secrets)
    assertNoLeaks(allOutput, secret, 'parity stdio')
  assertNoLeaks(allOutput, outside, 'parity stdio outside path')
  check(readFile(work, 'parser.go') == parserText,
        'parity stdio changed parser.go')

  console.log('parity-demo: PASS code-config list/status/agent/model, aliases/conflicts, no-base_seq read-only and stale conflict')
  console.log('parity-demo: PASS code-session create model/provider/variant, attach aliases, stale conflict')
  console.log('parity-demo: PASS code-row action_index select/activate/focus/range/no_row_action/CLI validation/stale conflict')
  console.log('parity-demo: PASS save-all success/noop/overwrite-failure/overwrite/stale conflict')
  console.log('parity-demo: PASS close-buffer path/dir/view/unsupported/missing/stale conflict')
  console.log('parity-demo: PASS view-range/view-point range/tab/EOF/read_only_view/CLI validation, seq stable')
  console.log('parity-demo: PASS goto-definition alpha/missing/no_word/escape/non-editable/CLI validation/stale conflict')
  console.log('parity-demo: PASS edit-role lifecycle/restore-save denials and CLI validation without leaks')
  return nowMs() - started
}

function scenarioCodeRowFocusAction(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'row-focus-work')
  const fixture = Path.join(tempRoot, 'row-focus.events.jsonl')
  const parserText = Array.from({ length: 30 }, (_, i) => 'line ' + (i + 1))
    .join('\n') + '\n'

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'parser.go', parserText)
  Fs.writeFileSync(fixture, [
    '{"type":"server.connected","data":{}}',
    '{"type":"session.created","data":{"sessionID":"ses_main","title":"Row actions","agent":"build"}}',
    '{"type":"session.execution.started","data":{"sessionID":"ses_main"}}',
    '{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_main","id":"call_diff","name":"edit","input":{"filePath":"parser.go"}}}',
    '{"type":"session.tool.success","data":{"sessionID":"ses_main","assistantMessageID":"msg_main","id":"call_diff","name":"edit","content":[{"type":"text","text":"Updated parser.go"}],"metadata":{"filePath":"parser.go","diff":"@@ -3 +5 @@\\n-oldA\\n+newA\\n@@ -20 +25 @@\\n-oldC\\n+newC"}}}',
    '{"type":"session.created","data":{"sessionID":"ses_sub","parentID":"ses_main","title":"scan tests","agent":"explore"}}',
    '{"type":"session.execution.started","data":{"sessionID":"ses_sub"}}',
    '{"type":"session.tool.called","data":{"sessionID":"ses_sub","assistantMessageID":"msg_sub","id":"call_sub_err","name":"bash","input":{"command":"ls"}}}',
    '{"type":"session.tool.failed","data":{"sessionID":"ses_sub","assistantMessageID":"msg_sub","id":"call_sub_err","name":"bash","content":[{"type":"text","text":"exit 1"}],"error":{"message":"command failed"}}}',
    '{"type":"session.execution.succeeded","data":{"sessionID":"ses_sub"}}',
  ].join('\n') + '\n', 'utf8')

  const script = [
    { op: 'hello' },
    { op: 'code-row', action: 'select', session: 'ses_sub',
      row_id: 'part:call_sub_err:tool-error' },
    { op: 'code-row', action: 'activate', session: 'ses_sub',
      action_index: 0 },
  ].map(c => JSON.stringify(c)).join('\n') + '\n'
  const r = runCliSync(binArgs(work, 'ses_parity_row_focus',
                               'ctx-parity-row-focus',
                               [ '--opencode-fixture', fixture ]), script)

  check(r.status === 0, 'code-row focus exit want 0 got ' + r.status +
        ' stderr=' + r.stderr + ' out=' + r.stdout.slice(0, 300))
  check(r.stderr === '', 'unexpected code-row focus stderr: ' + r.stderr)
  check(r.lines.length === 3 && r.lines[ 0 ].ok == true &&
        r.lines[ 1 ].ok == true &&
        r.lines[ 1 ].row_id == 'part:call_sub_err:tool-error',
        'code-row focus select mismatch: ' +
        JSON.stringify(r.lines).slice(0, 400))
  const seq = r.lines[ 1 ].seq
  const res = r.lines[ 2 ]

  check(res.ok == true && res.action == 'activate' &&
        res.row_action == 'focus' && res.action_index === 0 &&
        res.session == 'ses_sub' && res.row_id == 'part:call_sub_err:tool-error' &&
        res.seq === seq + 1 && res.audit &&
        res.audit.actor == 'agent:ses_parity_row_focus',
        'code-row focus action_index mismatch: ' +
        JSON.stringify(res).slice(0, 500))
  check(readFile(work, 'parser.go') == parserText,
        'code-row focus action modified parser.go')

  console.log('parity-demo: PASS code-row action_index focus action selects explicit row action')
  return nowMs() - started
}

function scenarioGotoHome(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'home-work')
  const home = Path.join(tempRoot, 'home-dir')
  const link = Path.join(tempRoot, 'home-link')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  Fs.mkdirSync(home, { recursive: true })
  writeFile(home, 'homefile.txt', 'home\n')
  Fs.mkdirSync(Path.join(home, 'sub'), { recursive: true })
  writeFile(home, 'sub/child.txt', 'child\n')
  Fs.symlinkSync(home, link)

  const envHome = { ...Process.env, HOME: home }
  const okScript = [
    { op: 'hello' },
    { op: 'goto-home' },
  ].map(c => JSON.stringify(c)).join('\n') + '\n'
  const ok = runCliSync(binArgs(work, 'ses_parity_home', 'ctx-parity-home'),
                        okScript, envHome)

  check(ok.status === 0, 'goto-home exit want 0 got ' + ok.status +
        ' stderr=' + ok.stderr + ' out=' + ok.stdout.slice(0, 300))
  check(ok.stderr === '', 'unexpected goto-home stderr: ' + ok.stderr)
  const gh = ok.lines[ 1 ]

  check(gh.ok == true && gh.path == '@home' && gh.mode == 'dir' &&
        gh.files >= 2 && typeof gh.view_id == 'string' &&
        gh.seq === 1 && gh.audit && gh.audit.actor == 'agent:ses_parity_home',
        'goto-home response mismatch: ' + JSON.stringify(gh).slice(0, 400))
  const dirView = findView(gh.view, gh.view_id)

  check(dirView && dirView.listing && dirView.listing.path == '@home' &&
        dirView.listing.entries.some(e => e.name == 'homefile.txt') &&
        dirView.listing.entries.some(e => e.name == 'sub'),
        'goto-home listing mismatch: ' + JSON.stringify(dirView).slice(0, 400))
  assertNoLeaks(ok.stdout, home, 'goto-home ok stdout')
  check(ok.stdout.includes(work) == false, 'goto-home ok leaked work path')

  const badScript = [
    { op: 'hello' },
    { op: 'goto-home', replace: 'yes' },
    { op: 'goto-home', open_in: 5 },
    { op: 'goto-home', bogus: 'SECRET_HOME_VALUE' },
  ].map(c => JSON.stringify(c)).join('\n') + '\n'
  const bad = runCliSync(binArgs(work, 'ses_parity_home_bad', 'ctx-parity-home-bad'),
                         badScript, envHome)

  check(bad.status === 4, 'goto-home validation exit want 4 got ' + bad.status +
        ' stderr=' + bad.stderr)
  check(bad.stderr === '', 'unexpected goto-home validation stderr: ' + bad.stderr)
  for (const line of bad.lines.slice(1)) {
    check(line.ok == false && line.type == 'cli_error' &&
          line.code == 'cli_invalid_command' && line.seq === 0,
          'goto-home cli validation mismatch: ' + JSON.stringify(line))
  }
  assertNoLeaks(bad.stdout, 'SECRET_HOME_VALUE', 'goto-home validation')
  assertNoLeaks(bad.stdout, home, 'goto-home validation home path')

  const linkScript = [
    { op: 'hello' },
    { op: 'goto-home' },
  ].map(c => JSON.stringify(c)).join('\n') + '\n'
  const linked = runCliSync(binArgs(work, 'ses_parity_home_link',
                                    'ctx-parity-home-link'),
                            linkScript, { ...Process.env, HOME: link })

  check(linked.status === 3, 'goto-home symlink exit want 3 got ' + linked.status +
        ' stderr=' + linked.stderr)
  check(linked.stderr === '', 'unexpected goto-home symlink stderr: ' +
        linked.stderr)
  check(linked.lines[ 1 ].ok == false &&
        linked.lines[ 1 ].code == 'dir_symlink' &&
        linked.lines[ 1 ].seq === 0,
        'goto-home symlink mismatch: ' + JSON.stringify(linked.lines[ 1 ]))
  assertNoLeaks(linked.stdout, link, 'goto-home symlink path')
  assertNoLeaks(linked.stdout, home, 'goto-home symlink target')
  assertNoLeaks(linked.stderr, link, 'goto-home symlink stderr')

  console.log('parity-demo: PASS goto-home success/list, CLI validation, symlink rejection without path leaks')
  return nowMs() - started
}

async function scenarioCommandSocket(tempRoot) {
  const started = nowMs()
  const runtime = Path.join(tempRoot, 'parity-runtime')
  const work = Path.join(tempRoot, 'parity-socket-work')
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const restorePath = Path.join(tempRoot, 'parity.restore.json')
  const bin = Fs.existsSync(builtBin) ? builtBin : wrapper
  let proc = null

  try {
    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.mkdirSync(work, { recursive: true })
    writeFile(work, 'a.txt', 'alpha\n')

    proc = spawn(bin, [
      '--service', 'socket',
      '--runtime-dir', runtime,
      '--work', work,
      '--context-id', 'ctx-parity-cmd',
      '--role', 'command',
      '--subscribe-queue', '4',
      '--dir-watch-interval', '0',
      '--restore-file', restorePath,
    ], { stdio: [ 'ignore', 'pipe', 'pipe' ], env: Process.env })
    let serviceOut = ''
    let serviceErr = ''

    proc.stdout.setEncoding('utf8')
    proc.stderr.setEncoding('utf8')
    proc.stdout.on('data', c => { serviceOut += c })
    proc.stderr.on('data', c => { serviceErr += c })
    const exitPromise = new Promise(resolve => {
      proc.on('close', (code, signal) => resolve({ code, signal }))
    })

    await waitForFile(socketPath)
    await waitForFile(tokenPath)
    const token = Fs.readFileSync(tokenPath, 'utf8').trim()
    const outputs = []
    const baseArgs = [ '--runtime', runtime ]

    function cli(args, script, label) {
      const r = runCliSync([ ...baseArgs, ...args ], script)

      outputs.push({ label, text: r.stdout + r.stderr })
      return r
    }

    // Prepare one editable view so read-only view-range/view-point can run.
    const preScript = [
      { op: 'hello' },
      { op: 'open-file', path: 'a.txt' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const pre = cli([ '--role', 'edit', '--session', 'ses_parity_pre' ],
                    preScript, 'pre-open')

    check(pre.status === 0 && pre.stderr === '' && pre.lines.length === 2 &&
          pre.lines[ 0 ].ok == true && pre.lines[ 1 ].ok == true &&
          pre.lines[ 1 ].seq === 1,
          'pre-open mismatch: ' + pre.stdout.slice(0, 300) + pre.stderr)
    const baseSeq = pre.lines[ 1 ].seq

    // Read-only: view-range/view-point allowed, new mutating/role ops denied.
    const roScript = [
      { op: 'hello' },
      { op: 'view' },
      { op: 'view-range', start_line: 0, count: 2 },
      { op: 'view-point', line: 0, col: 0 },
      { op: 'code-config', action: 'list' },
      { op: 'code-session', action: 'create' },
      { op: 'code-row', action: 'move' },
      { op: 'save-all' },
      { op: 'close-buffer' },
      { op: 'goto-home' },
      { op: 'goto-definition' },
      { op: 'lifecycle' },
      { op: 'lifecycle', action: 'quit' },
      { op: 'restore-save' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const ro = cli([ '--role', 'read-only', '--session', 'ses_parity_ro' ],
                   roScript, 'read-only')

    check(ro.status === 3, 'read-only exit want 3 got ' + ro.status +
          ' stderr=' + ro.stderr + ' out=' + ro.stdout.slice(0, 300))
    check(ro.stderr === '', 'unexpected read-only stderr: ' + ro.stderr)
    check(ro.lines.length === 14 && ro.lines[ 0 ].ok == true &&
          ro.lines[ 0 ].context.role == 'read-only' &&
          ro.lines[ 1 ].ok == true && ro.lines[ 1 ].seq === baseSeq,
          'read-only hello/view mismatch')
    check(ro.lines[ 2 ].ok == true && ro.lines[ 2 ].seq === baseSeq &&
          ro.lines[ 2 ].view_id && Array.isArray(ro.lines[ 2 ].lines) &&
          ro.lines[ 2 ].lines[ 0 ] == 'alpha',
          'read-only view-range mismatch: ' +
          JSON.stringify(ro.lines[ 2 ]).slice(0, 300))
    check(ro.lines[ 3 ].ok == true && ro.lines[ 3 ].seq === baseSeq &&
          ro.lines[ 3 ].offset === 0 && ro.lines[ 3 ].line === 0,
          'read-only view-point mismatch: ' +
          JSON.stringify(ro.lines[ 3 ]).slice(0, 300))
    for (let i = 4; i < ro.lines.length; i++) {
      check(ro.lines[ i ].ok == false &&
            ro.lines[ i ].code == 'capability_denied' &&
            ro.lines[ i ].seq === baseSeq,
            'read-only denial ' + i + ' mismatch: ' +
            JSON.stringify(ro.lines[ i ]).slice(0, 300))
    }
    check(Fs.existsSync(restorePath) == false,
          'read-only created restore file')

    // Edit role: lifecycle and restore-save denied, service remains usable.
    const editScript = [
      { op: 'hello' },
      { op: 'view' },
      { op: 'lifecycle' },
      { op: 'lifecycle', action: 'quit' },
      { op: 'restore-save' },
      { op: 'view' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const edit = cli([ '--role', 'edit', '--session', 'ses_parity_edit' ],
                     editScript, 'edit-role')

    check(edit.status === 3, 'edit role exit want 3 got ' + edit.status +
          ' stderr=' + edit.stderr)
    check(edit.stderr === '', 'unexpected edit role stderr: ' + edit.stderr)
    check(edit.lines[ 0 ].ok == true && edit.lines[ 0 ].context.role == 'edit' &&
          edit.lines[ 1 ].ok == true && edit.lines[ 1 ].seq === baseSeq,
          'edit role hello/view mismatch')
    for (let i = 2; i <= 4; i++) {
      check(edit.lines[ i ].ok == false &&
            edit.lines[ i ].code == 'capability_denied' &&
            edit.lines[ i ].seq === baseSeq,
            'edit role denial ' + i + ' mismatch: ' +
            JSON.stringify(edit.lines[ i ]).slice(0, 300))
    }
    check(edit.lines[ 5 ].ok == true && edit.lines[ 5 ].seq === baseSeq,
          'edit role service not alive after denials')
    check(Fs.existsSync(restorePath) == false,
          'edit role created restore file')

    // Command role CLI validation errors do not leak values/paths/tokens.
    const valScript = [
      { op: 'hello' },
      { op: 'lifecycle', action: 5 },
      { op: 'lifecycle', extra: 'SECRET_LIFECYCLE' },
      { op: 'restore-save', path: restorePath },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const val = cli([ '--role', 'command', '--session', 'ses_parity_val' ],
                    valScript, 'command-validation')

    check(val.status === 4, 'command validation exit want 4 got ' + val.status +
          ' stderr=' + val.stderr)
    check(val.stderr === '', 'unexpected command validation stderr: ' +
        val.stderr)
    for (const line of val.lines.slice(1)) {
      check(line.ok == false && line.type == 'cli_error' &&
            line.code == 'cli_invalid_command' && line.seq === baseSeq,
            'command validation mismatch: ' + JSON.stringify(line))
    }
    assertNoLeaks(val.stdout, 'SECRET_LIFECYCLE', 'command validation')
    assertNoLeaks(val.stdout, restorePath, 'command validation restore path')
    assertNoLeaks(val.stdout, token, 'command validation token')
    check(Fs.existsSync(restorePath) == false,
          'command validation created restore file')

    // Command role: stale tracked seq still works for lifecycle/restore-save
    // (no base_seq sent), then explicit lifecycle quit cleans up.
    const bumpedSeq = baseSeq + 1
    const cmdScript = [
      { op: 'hello' },
      { op: 'raw', request: { op: 'apply', event: [ 'type', 'x' ],
                              base_seq: baseSeq, source: 'window',
                              actor: 'window' } },
      { op: 'lifecycle', base_seq: baseSeq },
      { op: 'restore-save', base_seq: baseSeq },
      { op: 'lifecycle', action: 'quit', base_seq: baseSeq },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const cmd = cli([ '--role', 'command', '--session', 'ses_parity_cmd' ],
                    cmdScript, 'command')

    check(cmd.status === 0, 'command exit want 0 got ' + cmd.status +
          ' stderr=' + cmd.stderr + ' out=' + cmd.stdout.slice(0, 400))
    check(cmd.stderr === '', 'unexpected command stderr: ' + cmd.stderr)
    check(cmd.lines.length === 5 && cmd.lines[ 0 ].ok == true &&
          cmd.lines[ 0 ].context.role == 'command' &&
          cmd.lines[ 1 ].ok == true && cmd.lines[ 1 ].seq === bumpedSeq &&
          cmd.lines[ 1 ].audit.source == 'window',
          'command hello/raw mismatch: ' + JSON.stringify(cmd.lines).slice(0, 400))
    check(cmd.lines[ 2 ].ok == true &&
          cmd.lines[ 2 ].lifecycle == 'running' &&
          cmd.lines[ 2 ].context_id == 'ctx-parity-cmd' &&
          cmd.lines[ 2 ].role == 'command' && cmd.lines[ 2 ].seq === bumpedSeq,
          'command lifecycle status mismatch: ' +
          JSON.stringify(cmd.lines[ 2 ]).slice(0, 400))
    check(cmd.lines[ 3 ].ok == true && cmd.lines[ 3 ].schema &&
          cmd.lines[ 3 ].version && cmd.lines[ 3 ].bytes > 0 &&
          cmd.lines[ 3 ].buffers >= 1 && cmd.lines[ 3 ].views >= 1 &&
          cmd.lines[ 3 ].seq === bumpedSeq,
          'command restore-save mismatch: ' +
          JSON.stringify(cmd.lines[ 3 ]).slice(0, 400))
    check(cmd.lines[ 4 ].ok == true &&
          cmd.lines[ 4 ].lifecycle == 'quitting' &&
          cmd.lines[ 4 ].quitting == true &&
          cmd.lines[ 4 ].seq === bumpedSeq,
          'command lifecycle quit mismatch: ' +
          JSON.stringify(cmd.lines[ 4 ]).slice(0, 300))
    check(Fs.existsSync(restorePath) == true,
          'restore file not written')
    check((Fs.statSync(restorePath).mode & 0o777) === 0o600,
          'restore file mode wrong')
    check(Fs.readFileSync(restorePath, 'utf8').includes('ctx-parity-cmd'),
          'restore file missing context id')

    const exit = await exitPromise

    check(exit.code === 0, 'service exit code want 0 got ' + exit.code +
          ' stderr=' + serviceErr)
    check(Fs.existsSync(socketPath) == false,
          'socket not cleaned after lifecycle quit')
    check(Fs.existsSync(tokenPath) == false,
          'token not cleaned after lifecycle quit')
    check(serviceOut.includes(token) == false &&
          serviceErr.includes(token) == false,
          'token leaked into service output')
    for (const out of outputs) {
      assertNoLeaks(out.text, token, out.label + ' token')
      check(out.text.includes(restorePath) == false || out.label == 'command',
            out.label + ' leaked restore path')
    }

    console.log('parity-demo: PASS read-only view-range/view-point allowed, mutating/code-role ops denied, seq stable')
    console.log('parity-demo: PASS edit-role lifecycle/restore-save denials keep service alive')
    console.log('parity-demo: PASS command-role stale seq lifecycle status/restore-save no base_seq, quit cleanup, no token/path leaks')
    return nowMs() - started
  }
  finally {
    if (proc && proc.exitCode == null)
      proc.kill('SIGKILL')
  }
}

function assertNoProcessSecrets(text, label) {
  check(text.includes(procSecret) == false, label + ' leaked environ/cmdline secret')
  check(text.includes('ENV-DECOY') == false, label + ' leaked environ decoy')
  check(text.includes('cmdline-decoy') == false, label + ' leaked cmdline decoy')
}

async function scenarioProcessesStdio(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'parity-processes-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')

  const cli = new InteractiveCli(binArgs(work, 'ses_parity_proc', 'ctx-parity-proc',
    [ '--proc-root', procTrickyFixture, '--proc-tick-ms', '1000',
      '--proc-manual-tick' ]))
  let seq = 0

  async function step(cmd, label) {
    return cli.send(cmd, label)
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok == true && r.seq == 0 &&
        r.processes_access && r.processes_access.mode == 'host' &&
        r.processes_access.granted == true &&
        r.negotiated_capabilities &&
        r.negotiated_capabilities.includes('processes'),
        'processes hello mismatch: ' + JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'top' }, 'top open')
  check(r.ok == true && r.action == 'top' && r.created == true &&
        r.view_id == 'view-0' && r.seq == 1,
        'top open mismatch: ' + JSON.stringify(r).slice(0, 300))
  seq = r.seq
  let proc = r.processes

  check(proc.summary.state == 'ok' && proc.summary.sample == 0 &&
        proc.summary.sampled_at == 0 && proc.summary.interval_ms == 1000,
        'tricky fixture summary mismatch')
  check(proc.summary.scan.pids_seen == 8 && proc.summary.scan.rows_kept == 4 &&
        proc.summary.scan.skipped_denied == 1 &&
        proc.summary.scan.skipped_missing == 1 &&
        proc.summary.scan.skipped_malformed == 2 &&
        proc.summary.scan.truncated == false,
        'tricky fixture scan counters mismatch: ' +
        JSON.stringify(proc.summary.scan))
  check(proc.summary.tasks.total == 4 && proc.summary.tasks.running == 1 &&
        proc.summary.tasks.sleeping == 2 && proc.summary.tasks.zombie == 1,
        'tricky fixture tasks mismatch')
  check(JSON.stringify(proc.rows.map(x => x.id)) ==
        JSON.stringify([ '10:700', '11:800', '12:900', '17:1000' ]),
        'tricky fixture rows mismatch')
  const map = {}

  for (const row of proc.rows)
    map[ row.id ] = row
  check(map[ '10:700' ].comm == 'weird (proc) name )',
        'tricky fixture comm parse mismatch')
  check(map[ '11:800' ].comm == 'eleven' &&
        map[ '11:800' ].rss_bytes == 16 * proc.summary.page_size_bytes,
        'tricky fixture stat rss fallback mismatch')
  check(map[ '12:900' ].comm == 'twelve stat' &&
        map[ '12:900' ].state == 'Z', 'tricky fixture missing comm fallback mismatch')
  check(map[ '17:1000' ].comm == 'seventeen' &&
        map[ '17:1000' ].state == 'R', 'tricky fixture status Name fallback mismatch')
  for (const row of proc.rows)
    check(Object.prototype.hasOwnProperty.call(row, 'cmdline') == false,
          'tricky row exposed cmdline')
  const sv = r.view.views.find(v => v.kind == 'processes')

  check(sv && sv.surface == 'top' && sv.editable == false &&
        sv.line_count == 4 && sv.rows.length == 4 &&
        JSON.stringify(sv.processes) == JSON.stringify(proc),
        'tricky processes SurfaceView mismatch')

  // Window mutation bumps seq without advancing the CLI tracked seq.
  r = await step({ op: 'raw', request: { op: 'top', base_seq: seq,
                                         source: 'window', actor: 'window' } },
                 'raw window top 1')
  check(r.ok == true && r.seq == seq + 1, 'raw window top 1 mismatch')
  let currentSeq = r.seq

  // refresh/tick are read-only: explicit stale base_seq is ignored, seq stable.
  r = await step({ op: 'processes', action: 'refresh', base_seq: seq },
                 'refresh readonly')
  check(r.ok == true && r.action == 'refresh' && r.sample == 1 &&
        r.sampled_at == 0 && r.seq == currentSeq,
        'refresh readonly mismatch: ' + JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'raw', request: { op: 'top', base_seq: currentSeq,
                                         source: 'window', actor: 'window' } },
                 'raw window top 2')
  check(r.ok == true && r.seq == currentSeq + 1, 'raw window top 2 mismatch')
  currentSeq = r.seq

  r = await step({ op: 'processes', action: 'tick', base_seq: currentSeq - 1 },
                 'tick readonly')
  check(r.ok == true && r.action == 'tick' && r.sample == 2 &&
        r.sampled_at == 1000 && r.seq == currentSeq &&
        r.changed == true, 'tick readonly mismatch: ' +
        JSON.stringify(r).slice(0, 300))
  proc = r.view.views.find(v => v.kind == 'processes').processes
  check(proc.summary.sample == 2 && proc.summary.sampled_at == 1000,
        'tick summary mismatch')

  // Mutating sort still sends base_seq (conflict after a window bump).
  r = await step({ op: 'raw', request: { op: 'top', base_seq: currentSeq,
                                         source: 'window', actor: 'window' } },
                 'raw window top 3')
  check(r.ok == true && r.seq == currentSeq + 1, 'raw window top 3 mismatch')
  const latestSeq = r.seq

  r = await step({ op: 'processes', action: 'sort', key: 'pid' },
                 'stale sort conflict')
  check(r.ok == false && r.code == 'conflict' && r.base_seq == currentSeq &&
        r.current_seq == latestSeq && r.seq == latestSeq,
        'stale sort conflict mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'view' }, 're-read view')
  check(r.ok == true && r.seq == latestSeq, 'view re-read mismatch')
  seq = latestSeq

  r = await step({ op: 'processes', action: 'sort', key: 'pid',
                   direction: 'asc' }, 'sort pid asc')
  check(r.ok == true && r.action == 'sort' && r.sort.key == 'pid' &&
        r.sort.direction == 'asc' && r.seq == seq + 1 &&
        r.view.views.find(v => v.kind == 'processes').processes.rows
          .map(x => x.id).join(',') == '10:700,11:800,12:900,17:1000',
        'sort pid asc mismatch')
  seq = r.seq

  r = await step({ op: 'processes', action: 'filter', value: 'weird' },
                 'filter weird')
  check(r.ok == true && r.filter == 'weird' && r.seq == seq + 1 &&
        r.view.views.find(v => v.kind == 'processes').processes.row_count == 1,
        'filter weird mismatch')
  seq = r.seq
  r = await step({ op: 'processes', action: 'clear-filter' }, 'clear-filter')
  check(r.ok == true && r.filter == '' && r.seq == seq + 1,
        'clear-filter mismatch')
  seq = r.seq
  r = await step({ op: 'processes', action: 'move', row_id: '17:1000' },
                 'move row_id')
  check(r.ok == true && r.row == 3 && r.row_id == '17:1000' &&
        r.seq == seq + 1, 'move row_id mismatch')
  seq = r.seq
  r = await step({ op: 'processes', action: 'select', row: 1 }, 'select row')
  check(r.ok == true && r.row == 1 && r.row_id == '11:800' &&
        r.seq == seq + 1, 'select row mismatch')
  seq = r.seq
  r = await step({ op: 'processes', action: 'scroll', y: 99 },
                 'scroll clamp')
  check(r.ok == true && r.scroll.y == 0 && r.seq == seq + 1,
        'scroll clamp mismatch')
  seq = r.seq
  const viewId = r.view_id

  r = await step({ op: 'processes', action: 'close' }, 'processes close')
  check(r.ok == true && r.action == 'close' && r.closed_view_id == viewId &&
        r.seq == seq + 1, 'processes close mismatch')
  seq = r.seq
  r = await step({ op: 'processes', action: 'sort', key: 'pid' },
                 'processes required')
  check(r.ok == false && r.code == 'processes_required' &&
        r.no_mutation == true && r.seq == seq,
        'processes_required mismatch')

  const exit = await cli.endInput()

  check(exit.code === 3, 'processes stdio exit want 3 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected processes stdio stderr: ' + exit.stderr)
  const text = cli.lines.map(l => JSON.stringify(l)).join('\n')

  assertNoProcessSecrets(text, 'processes stdio transcript')
  assertNoProcessSecrets(exit.stderr, 'processes stdio stderr')
  check(readFile(work, 'a.txt') == 'alpha\n', 'processes stdio changed workspace')
  console.log('parity-demo: PASS processes stdio fixture top/sort/filter/move/select/refresh/tick, stale conflict, no secrets')

  // CLI invalid-field validation never reaches the service or echoes values.
  const badScript = [
    { op: 'hello' },
    { op: 'processes', action: 'sort', key: 'pid',
      cmdline: '--password=' + procSecret },
    { op: 'processes', action: 'sort', key: 'pid', environ: procSecret },
    { op: 'processes', action: 'signal' },
    { op: 'top', bogus: procSecret },
    { op: 'view' },
  ].map(c => JSON.stringify(c)).join('\n') + '\n'
  const bad = runCliSync(binArgs(work, 'ses_parity_proc_bad', 'ctx-parity-proc-bad',
    [ '--proc-root', procTrickyFixture, '--proc-tick-ms', '1000',
      '--proc-manual-tick' ]), badScript)

  check(bad.status === 4, 'processes invalid-field exit want 4 got ' + bad.status +
        ' stderr=' + bad.stderr)
  check(bad.stderr === '', 'unexpected processes invalid-field stderr: ' + bad.stderr)
  check(bad.lines.length === 6 && bad.lines[ 0 ].ok == true &&
        bad.lines[ 0 ].seq === 0, 'processes invalid-field hello mismatch')
  for (let i = 1; i <= 4; i++) {
    check(bad.lines[ i ].ok == false && bad.lines[ i ].type == 'cli_error' &&
          bad.lines[ i ].code == 'cli_invalid_command' &&
          bad.lines[ i ].seq === 0,
          'processes invalid-field ' + i + ' mismatch: ' +
          JSON.stringify(bad.lines[ i ]).slice(0, 300))
  }
  check(bad.lines[ 5 ].ok == true && bad.lines[ 5 ].seq === 0 &&
        bad.lines[ 5 ].view.views.some(v => v.kind == 'processes') == false,
        'processes invalid-field mutated view')
  assertNoProcessSecrets(bad.stdout + bad.stderr, 'processes invalid-field output')
  console.log('parity-demo: PASS processes CLI invalid-field cli_invalid_command, no cmdline/environ/secret echo')

  return nowMs() - started
}

async function scenarioProcessesSocket(tempRoot) {
  const started = nowMs()
  const runtime = Path.join(tempRoot, 'parity-proc-runtime')
  const work = Path.join(tempRoot, 'parity-proc-socket-work')
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const hostTokenPath = Path.join(runtime, 'host-token')
  const bin = Fs.existsSync(builtBin) ? builtBin : wrapper
  let proc = null

  try {
    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.mkdirSync(work, { recursive: true })
    writeFile(work, 'a.txt', 'alpha\n')

    proc = spawn(bin, [
      '--service', 'socket',
      '--runtime-dir', runtime,
      '--work', work,
      '--context-id', 'ctx-parity-proc-sock',
      '--role', 'command',
      '--subscribe-queue', '4',
      '--dir-watch-interval', '0',
      '--proc-root', procBasicFixture,
      '--proc-tick-ms', '1000',
      '--proc-manual-tick',
    ], { stdio: [ 'ignore', 'pipe', 'pipe' ], env: Process.env })
    let serviceOut = ''
    let serviceErr = ''

    proc.stdout.setEncoding('utf8')
    proc.stderr.setEncoding('utf8')
    proc.stdout.on('data', c => { serviceOut += c })
    proc.stderr.on('data', c => { serviceErr += c })
    const exitPromise = new Promise(resolve => {
      proc.on('close', (code, signal) => resolve({ code, signal }))
    })

    await waitForFile(socketPath)
    await waitForFile(tokenPath)
    check(Fs.existsSync(hostTokenPath), 'host-token missing in host socket mode')
    const token = Fs.readFileSync(tokenPath, 'utf8').trim()
    const outputs = []
    const baseArgs = [ '--runtime', runtime ]

    function cli(args, script, label) {
      const r = runCliSync([ ...baseArgs, ...args ], script)

      outputs.push({ label, text: r.stdout + r.stderr })
      return r
    }

    // Agent/container client has only runtime token/socket (no host_token):
    // host-mode processes capability is denied by default, layout redacted.
    const script = [
      { op: 'hello' },
      { op: 'top' },
      { op: 'processes', action: 'sort', key: 'pid' },
      { op: 'processes', action: 'refresh' },
      { op: 'view' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const denied = cli([ '--role', 'edit', '--session', 'ses_parity_proc_sock' ],
                       script, 'processes-socket-denied')

    check(denied.status === 3, 'processes socket denied exit want 3 got ' +
          denied.status + ' stderr=' + denied.stderr)
    check(denied.stderr === '', 'unexpected processes socket stderr: ' + denied.stderr)
    check(denied.lines.length === 5 && denied.lines[ 0 ].ok == true &&
          denied.lines[ 0 ].context.role == 'edit' &&
          denied.lines[ 0 ].processes_access &&
          denied.lines[ 0 ].processes_access.mode == 'host' &&
          denied.lines[ 0 ].processes_access.granted == false &&
          (!denied.lines[ 0 ].negotiated_capabilities ||
           !denied.lines[ 0 ].negotiated_capabilities.includes('processes')),
          'processes socket hello mismatch: ' +
          JSON.stringify(denied.lines[ 0 ]).slice(0, 300))
    for (let i = 1; i <= 3; i++) {
      check(denied.lines[ i ].ok == false &&
            denied.lines[ i ].code == 'capability_denied' &&
            denied.lines[ i ].capability == 'processes' &&
            denied.lines[ i ].mode == 'host' &&
            denied.lines[ i ].no_mutation == true &&
            denied.lines[ i ].seq === 0,
            'processes socket denial ' + i + ' mismatch: ' +
            JSON.stringify(denied.lines[ i ]).slice(0, 300))
    }
    check(denied.lines[ 1 ].op == 'top' &&
          denied.lines[ 2 ].op == 'processes' &&
          denied.lines[ 3 ].op == 'processes',
          'processes socket denial op mismatch')
    check(denied.lines[ 4 ].ok == true && denied.lines[ 4 ].seq === 0 &&
          denied.lines[ 4 ].view.views.some(v => v.kind == 'processes') == false,
          'processes socket denial created a view')
    assertNoProcessSecrets(denied.stdout + denied.stderr, 'processes socket denied')
    check(denied.stdout.includes('1001:500') == false &&
          denied.stdout.includes('proc one') == false,
          'processes socket denied leaked process data')

    // Invalid CLI fields over socket never echo secrets/paths/tokens.
    const badScript = [
      { op: 'hello' },
      { op: 'processes', action: 'filter', value: 'x', cmdline: procSecret },
      { op: 'top', secret: procSecret },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const bad = cli([ '--role', 'edit', '--session', 'ses_parity_proc_sock_bad' ],
                    badScript, 'processes-socket-invalid')

    check(bad.status === 4, 'processes socket invalid exit want 4 got ' +
          bad.status + ' stderr=' + bad.stderr)
    check(bad.stderr === '', 'unexpected processes socket invalid stderr: ' +
        bad.stderr)
    check(bad.lines.length === 3 && bad.lines[ 0 ].ok == true &&
          bad.lines[ 1 ].type == 'cli_error' &&
          bad.lines[ 1 ].code == 'cli_invalid_command' &&
          bad.lines[ 2 ].type == 'cli_error' &&
          bad.lines[ 2 ].code == 'cli_invalid_command',
          'processes socket invalid mismatch')
    assertNoProcessSecrets(bad.stdout + bad.stderr, 'processes socket invalid')
    assertNoLeaks(bad.stdout + bad.stderr, token, 'processes socket invalid token')

    // Command-role cleanup via lifecycle quit.
    const quitScript = [
      { op: 'hello' },
      { op: 'lifecycle', action: 'quit' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const quit = cli([ '--role', 'command', '--session', 'ses_parity_proc_quit' ],
                     quitScript, 'processes-socket-quit')

    check(quit.status === 0, 'processes socket quit exit want 0 got ' +
          quit.status + ' stderr=' + quit.stderr)
    check(quit.stderr === '', 'unexpected processes socket quit stderr: ' +
        quit.stderr)
    check(quit.lines.length === 2 && quit.lines[ 0 ].ok == true &&
          quit.lines[ 1 ].ok == true && quit.lines[ 1 ].lifecycle == 'quitting' &&
          quit.lines[ 1 ].quitting == true,
          'processes socket quit mismatch')

    const exit = await exitPromise

    check(exit.code === 0, 'processes socket service exit want 0 got ' + exit.code +
          ' stderr=' + serviceErr)
    check(Fs.existsSync(socketPath) == false,
          'processes socket not cleaned after lifecycle quit')
    check(Fs.existsSync(tokenPath) == false,
          'processes token not cleaned after lifecycle quit')
    check(Fs.existsSync(hostTokenPath) == false,
          'processes host-token not cleaned after lifecycle quit')
    assertNoProcessSecrets(serviceOut + serviceErr, 'processes socket service output')
    check(serviceOut.includes(token) == false && serviceErr.includes(token) == false,
          'processes token leaked into service output')
    for (const out of outputs) {
      assertNoProcessSecrets(out.text, out.label)
      assertNoLeaks(out.text, token, out.label + ' token')
      assertNoLeaks(out.text, hostTokenPath, out.label + ' host-token path')
    }

    console.log('parity-demo: PASS processes socket default host denial (agent/container visibility), redaction, cleanup, no leaks')
    return nowMs() - started
  }
  finally {
    if (proc && proc.exitCode == null)
      proc.kill('SIGKILL')
  }
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-parity-demo-'))

  try {
    const t1 = await scenarioStdioFixture(tempRoot)
    const t2 = scenarioCodeRowFocusAction(tempRoot)
    const t3 = scenarioGotoHome(tempRoot)
    const t4 = await scenarioCommandSocket(tempRoot)
    const t5 = await scenarioProcessesStdio(tempRoot)
    const t6 = await scenarioProcessesSocket(tempRoot)

    console.log('')
    console.log('agent-cli parity demo: PASS')
    console.log('timing: stdio-fixture=' + t1 + 'ms row-focus=' + t2 +
                'ms goto-home=' + t3 + 'ms command-socket=' + t4 +
                'ms processes=' + t5 + 'ms processes-socket=' + t6 + 'ms')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  await main()
}
catch (err) {
  console.error('agent-cli parity demo: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
