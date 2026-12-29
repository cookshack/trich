#!/usr/bin/env node

// M8-T23 code-config (agents/models catalog, selection, status) checks.
// Fixture path covers catalogs, switching, validation/no-mutation, selected
// event state, per-session isolation, create-with-model, default create,
// restore compatibility (present + absent fields), role gating, no-adapter
// errors and canonical .state/.frame stability. Mock opencode v2 HTTP path
// proves GET/POST paths/bodies/auth, variants parsing, 503/404/400 errors,
// redaction/no token leaks and create+switchModel sequencing.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Http from 'node:http'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[ 2 ] || Path.join(logicDir, '.build', 'trich-service'))

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

class StdioSession {
  constructor(args, env) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.fatal = null
    this.exited = null
    this.child = spawn(binary, args, {
      env: { ...Process.env, ...(env || {}) },
      stdio: [ 'pipe', 'pipe', 'pipe' ],
    })
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exited = { code, signal }
        resolve(this.exited)
        for (const w of this.waiters.splice(0))
          w.reject(new Error('session closed code=' + code + ' signal=' + signal +
            ' stderr=' + this.stderr.trim()))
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
        if (raw.trim() == '')
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.abort(new Error('non-JSON line: ' + raw.slice(0, 200)))
          return
        }
        this.lines.push(value)
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', c => { this.stderr += c })
    this.child.on('error', err => this.abort(err))
  }

  abort(err) {
    if (this.fatal == null)
      this.fatal = err
    for (const w of this.waiters.splice(0))
      w.reject(err)
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ line ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(line)
      }
    }
  }

  waitFor(pred, desc, timeoutMs = 5000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = { pred, resolve: v => { clearTimeout(timer); resolve(v) },
                  reject: e => { clearTimeout(timer); reject(e) } }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc +
          ' buffered=' + this.lines.slice(0, 4).map(l => JSON.stringify(l).slice(0, 180)).join(' | ') +
          ' stderr=' + this.stderr.trim()))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.child.stdin.write(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    return await this.waitFor(v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs)
  }

  async close() {
    this.child.stdin.end()
    const r = await this.exitPromise

    check(r.code === 0, 'stdio session exit code=' + r.code + ' signal=' + r.signal +
      ' stderr=' + this.stderr.trim())
    check(this.stderr.trim() === '', 'unexpected stdio stderr: ' + this.stderr.trim())
    return r
  }
}

async function openService(work, adapterArgs, opts = {}) {
  const role = opts.role || 'edit'
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    ...adapterArgs,
    '--context-id', opts.contextId || 'ctx-code-config',
    '--role', role,
  ]

  if (opts.restoreFile)
    args.push('--restore-file', opts.restoreFile)
  const s = new StdioSession(args, opts.env)
  let counter = 0
  const request = async (op, fields = {}) => {
    if (typeof op !== 'string')
      return await s.request(op)
    const id = 'r' + (++counter)

    return await s.request({ v: 1, id, op, ...fields })
  }
  const hello = await request('hello', {
    protocol: 'trich-context', protocol_version: 1, role,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  check(Array.isArray(hello.capabilities) && hello.capabilities.includes('code-config'),
    'hello missing code-config capability')
  return { s, request, hello }
}

async function closeService(svc) {
  await svc.s.close().catch(() => {})
  if (svc.s.exited == null) {
    svc.s.child.kill('SIGKILL')
    await svc.s.exitPromise.catch(() => {})
  }
}

function writeFixture(path, events) {
  Fs.writeFileSync(path, events.map(e => JSON.stringify(e)).join('\n') + '\n', 'utf8')
}

function findView(view, sessionId) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
    v.external.session_id === sessionId) || null
}

function findSessionDomain(view, sessionId) {
  return view.domain.sessions.find(s => s.id === sessionId) || null
}

function fixtureRegex(work, tempRoot, name) {
  return Path.join(tempRoot, name)
}

async function testFixture(tempRoot) {
  const work = Path.join(tempRoot, 'fixture-work')
  const fixture = fixtureRegex(work, tempRoot, 'fixture.events.jsonl')
  const restoreFile = Path.join(tempRoot, 'fixture-restore.json')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, [
    { type: 'server.connected', data: {} },
    { type: 'session.created', data: {
      sessionID: 'ses_seed', title: 'Seed Session', agent: 'build',
      model: { id: 'gpt-5', providerID: 'openai', variant: 'medium' },
    } },
    { type: 'session.created', data: {
      sessionID: 'ses_other', title: 'Other Session', agent: 'build',
    } },
    // Selection events after create update state (including gap-style replay).
    { type: 'session.agent.selected', data: {
      sessionID: 'ses_seed', agent: 'planner',
    } },
    { type: 'session.model.selected', data: {
      sessionID: 'ses_seed',
      model: { id: 'claude-sonnet-4', providerID: 'anthropic', variant: 'high' },
    } },
  ])
  const svc = await openService(work, [
    '--opencode-fixture', fixture,
    '--opencode-supervisor', Path.join(tempRoot, 'no-supervisor'),
  ], {
    role: 'command', contextId: 'ctx-fixture-config', restoreFile,
  })

  try {
    const state0 = await svc.request('state')
    const seedView0 = findView(state0.view, 'ses_seed')

    check(state0.ok === true && seedView0, 'fixture seed view missing')
    check(seedView0.external.agent === 'planner' &&
      seedView0.external.model === 'claude-sonnet-4' &&
      seedView0.external.provider === 'anthropic' &&
      seedView0.external.variant === 'high',
      'selection events did not update external view: ' +
      JSON.stringify(seedView0.external))
    const seedDom0 = findSessionDomain(state0.view, 'ses_seed')

    check(seedDom0 && seedDom0.agent === 'planner' &&
      seedDom0.model === 'claude-sonnet-4' &&
      seedDom0.provider === 'anthropic' && seedDom0.variant === 'high',
      'selection events did not update domain session: ' +
      JSON.stringify(seedDom0))

    const listAll = await svc.request('code-config', { action: 'list' })

    check(listAll.ok === true && listAll.action === 'list' &&
      listAll.kind === 'all' && Array.isArray(listAll.agents) &&
      listAll.agents.length === 4 &&
      listAll.agents[0].id === 'build' && listAll.agents[1].id === 'planner' &&
      listAll.agents[2].id === 'explore' && listAll.agents[2].hidden === true &&
      Array.isArray(listAll.providers) && listAll.providers.length === 2 &&
      listAll.providers[0].id === 'openai' && listAll.providers[0].name === 'OpenAI' &&
      listAll.providers[1].id === 'anthropic' &&
      Array.isArray(listAll.models) && listAll.models.length === 2 &&
      listAll.models[0].id === 'gpt-5' &&
      listAll.models[0].provider_id === 'openai' &&
      listAll.models[0].variants.join(',') === 'low,medium,high' &&
      listAll.models[1].id === 'claude-sonnet-4' &&
      listAll.models[1].variants.join(',') === 'low,high',
      'fixture list all mismatch: ' + JSON.stringify(listAll).slice(0, 600))
    const listAgents = await svc.request('code-config', {
      action: 'list', kind: 'agents',
    })

    check(listAgents.ok === true && listAgents.agents.length === 4 &&
      listAgents.models === undefined, 'list agents mismatch: ' +
      JSON.stringify(listAgents).slice(0, 400))
    const listModels = await svc.request('code-config', {
      action: 'list', item: 'models',
    })

    check(listModels.ok === true && listModels.models.length === 2 &&
      listModels.agents === undefined, 'list models mismatch: ' +
      JSON.stringify(listModels).slice(0, 400))
    const listProviders = await svc.request('code-config', {
      action: 'list', kind: 'providers',
    })

    check(listProviders.ok === true && listProviders.providers.length === 2 &&
      listProviders.providers[0].id === 'openai' &&
      listProviders.models === undefined, 'list providers mismatch: ' +
      JSON.stringify(listProviders).slice(0, 400))
    const listProviderModels = await svc.request('code-config', {
      action: 'list', kind: 'models', provider: 'anthropic',
    })

    check(listProviderModels.ok === true && listProviderModels.provider === 'anthropic' &&
      listProviderModels.models.length === 1 &&
      listProviderModels.models[0].id === 'claude-sonnet-4',
      'list provider models mismatch: ' +
      JSON.stringify(listProviderModels).slice(0, 400))

    for (const [ label, fields ] of [
      [ 'bad kind', { action: 'list', kind: 'bogus' } ],
      [ 'bad kind type', { action: 'list', kind: 4 } ],
      [ 'empty action type', { action: 7 } ],
      [ 'unknown action', { action: 'delete' } ],
      [ 'empty agent', { action: 'agent', agent: '', session: 'ses_seed' } ],
      [ 'bad model', { action: 'model', model: '', session: 'ses_seed' } ],
    ]) {
      const r = await svc.request('code-config', fields)

      check(r.ok === false && r.code === 'invalid_request' && r.seq === state0.seq,
        label + ' invalid rejection mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    const afterInvalid = await svc.request('state')

    check(afterInvalid.seq === state0.seq && afterInvalid.state === state0.state &&
      afterInvalid.frame === state0.frame &&
      findView(afterInvalid.view, 'ses_seed').external.agent === 'planner',
      'invalid code-config mutated state')

    const statusSeed = await svc.request('code-config', {
      action: 'status', view: seedView0.id,
    })

    check(statusSeed.ok === true && statusSeed.action === 'status' &&
      statusSeed.view_id === seedView0.id && statusSeed.session_id === 'ses_seed' &&
      statusSeed.agent === 'planner' && statusSeed.model === 'claude-sonnet-4' &&
      statusSeed.provider === 'anthropic' && statusSeed.variant === 'high',
      'status view mismatch: ' + JSON.stringify(statusSeed).slice(0, 400))

    const swAgent = await svc.request('code-config', {
      action: 'agent', agent: 'build', session: 'ses_seed', base_seq: state0.seq,
    })

    check(swAgent.ok === true && swAgent.seq === state0.seq + 1 &&
      swAgent.action === 'session.agent' && swAgent.agent === 'build' &&
      swAgent.model === 'claude-sonnet-4' &&
      swAgent.adapter === 'fake-opencode',
      'switch agent mismatch: ' + JSON.stringify(swAgent).slice(0, 400))
    const vSeed1 = findView(swAgent.view, 'ses_seed')

    check(vSeed1 && vSeed1.external.agent === 'build' &&
      vSeed1.external.model === 'claude-sonnet-4' &&
      findSessionDomain(swAgent.view, 'ses_seed').agent === 'build' &&
      findView(swAgent.view, 'ses_other').external.agent === 'build' &&
      findView(swAgent.view, 'ses_other').external.model === undefined,
      'switch agent view/domain/isolation mismatch')

    const swModel = await svc.request('code-config', {
      action: 'model', model: 'gpt-5', provider: 'openai', variant: 'low',
      view: vSeed1.id, base_seq: swAgent.seq,
    })

    check(swModel.ok === true && swModel.seq === swAgent.seq + 1 &&
      swModel.action === 'session.model' && swModel.model === 'gpt-5' &&
      swModel.provider === 'openai' && swModel.variant === 'low',
      'switch model mismatch: ' + JSON.stringify(swModel).slice(0, 400))
    const vSeed2 = findView(swModel.view, 'ses_seed')

    check(vSeed2.external.model === 'gpt-5' &&
      vSeed2.external.provider === 'openai' &&
      vSeed2.external.variant === 'low' &&
      findSessionDomain(swModel.view, 'ses_seed').model === 'gpt-5' &&
      findView(swModel.view, 'ses_other').external.model === undefined,
      'switch model view/domain/isolation mismatch')

    const swClear = await svc.request('code-config', {
      action: 'model', model: 'gpt-5', provider_id: 'openai',
      session: 'ses_seed', base_seq: swModel.seq,
    })

    check(swClear.ok === true && swClear.seq === swModel.seq + 1 &&
      swClear.model === 'gpt-5' && swClear.variant === '',
      'switch model clear variant mismatch: ' +
      JSON.stringify(swClear).slice(0, 300))
    check(findView(swClear.view, 'ses_seed').external.variant === undefined ||
      findView(swClear.view, 'ses_seed').external.variant === '',
      'cleared variant still present')

    const seqBeforeErr = swClear.seq
    const viewBeforeErr = JSON.stringify(swClear.view)

    for (const [ label, fields, code ] of [
      [ 'unknown agent', {
        action: 'agent', agent: 'bogus', session: 'ses_seed',
      }, 'agent_not_found' ],
      [ 'unknown session agent', {
        action: 'agent', agent: 'build', session: 'ses_missing',
      }, 'session_not_found' ],
      [ 'unknown model', {
        action: 'model', model: 'nope', provider: 'openai', session: 'ses_seed',
      }, 'model_not_found' ],
      [ 'provider mismatch', {
        action: 'model', model: 'gpt-5', provider: 'anthropic', session: 'ses_seed',
      }, 'model_not_found' ],
      [ 'bad variant', {
        action: 'model', model: 'gpt-5', provider: 'openai', variant: 'bogus',
        session: 'ses_seed',
      }, 'variant_unsupported' ],
      [ 'unknown view', {
        action: 'model', model: 'gpt-5', view: 'view_missing',
      }, 'session_not_found' ],
    ]) {
      const r = await svc.request('code-config', {
        ...fields, base_seq: seqBeforeErr,
      })

      check(r.ok === false && r.code === code && r.seq === seqBeforeErr,
        label + ' error mismatch: ' + JSON.stringify(r).slice(0, 400))
    }
    const stateErr = await svc.request('state')

    check(stateErr.seq === seqBeforeErr && stateErr.state === state0.state &&
      stateErr.frame === state0.frame && JSON.stringify(stateErr.view) === viewBeforeErr,
      'code-config errors mutated state/view')

    // code-session create with model validates before create and applies via
    // switchModel after create.
    const createBad = await svc.request('code-session', {
      action: 'create', title: 'Bad model', agent: 'build',
      model: 'nope', provider: 'openai', base_seq: stateErr.seq,
    })

    check(createBad.ok === false && createBad.code === 'model_not_found' &&
      createBad.seq === stateErr.seq,
      'create unknown model mismatch: ' + JSON.stringify(createBad).slice(0, 400))
    const createVariantBad = await svc.request('code-session', {
      action: 'create', title: 'Bad variant', agent: 'build',
      model: 'gpt-5', provider: 'openai', variant: 'bogus',
      base_seq: stateErr.seq,
    })

    check(createVariantBad.ok === false &&
      createVariantBad.code === 'variant_unsupported' &&
      createVariantBad.seq === stateErr.seq,
      'create bad variant mismatch: ' + JSON.stringify(createVariantBad).slice(0, 400))
    const createContainer = await svc.request('code-session', {
      action: 'create', title: 'Container model', agent: 'build',
      model: 'gpt-5', provider: 'openai', container: true,
      base_seq: stateErr.seq,
    })

    check(createContainer.ok === false && createContainer.code === 'supervisor_unavailable' &&
      createContainer.seq === stateErr.seq,
      'create container+model without supervisor mismatch: ' +
      JSON.stringify(createContainer).slice(0, 400))

    const created = await svc.request('code-session', {
      action: 'create', title: 'With Model', agent: 'planner',
      model: 'claude-sonnet-4', provider: 'anthropic', variant: 'high',
      base_seq: stateErr.seq,
    })

    check(created.ok === true && created.seq === stateErr.seq + 1 &&
      created.created === true && created.agent === 'planner' &&
      created.model === 'claude-sonnet-4' &&
      created.provider === 'anthropic' && created.variant === 'high',
      'create with model mismatch: ' + JSON.stringify(created).slice(0, 500))
    const createdView = findView(created.view, created.session_id)

    check(createdView && createdView.external.agent === 'planner' &&
      createdView.external.model === 'claude-sonnet-4' &&
      createdView.external.provider === 'anthropic' &&
      createdView.external.variant === 'high' &&
      findSessionDomain(created.view, created.session_id).model === 'claude-sonnet-4',
      'created with model view/domain mismatch')

    const createdDefault = await svc.request('code-session', {
      action: 'create', title: 'Default Agent', base_seq: created.seq,
    })

    check(createdDefault.ok === true && createdDefault.agent === 'planner' &&
      createdDefault.model === undefined && createdDefault.variant === undefined &&
      createdDefault.view_id !== created.view_id,
      'default create changed agent/model: ' +
      JSON.stringify(createdDefault).slice(0, 400))

    const stateFinal = await svc.request('state')

    check(stateFinal.state === state0.state && stateFinal.frame === state0.frame,
      'code-config ops changed canonical .state/.frame')
    const saved = await svc.request('restore-save')

    check(saved.ok === true && Fs.existsSync(restoreFile),
      'restore-save failed: ' + JSON.stringify(saved).slice(0, 300))
    const restore = JSON.parse(Fs.readFileSync(restoreFile, 'utf8'))
    const restoredSeed = (restore.views || []).find(v => v.external &&
      v.external.session_id === 'ses_seed')

    check(restoredSeed && restoredSeed.external.model === 'gpt-5' &&
      restoredSeed.external.provider === 'openai' &&
      restoredSeed.external.agent === 'build',
      'restore-save view missing model fields: ' +
      JSON.stringify(restore.views).slice(0, 600))
    const restoredDom = (restore.domain && restore.domain.sessions || [])
      .find(s => s.id === 'ses_seed')

    check(restoredDom && restoredDom.model === 'gpt-5' &&
      restoredDom.provider === 'openai',
      'restore-save domain missing model fields')

    // Restart from restore and verify additive fields survive.
    await closeService(svc)
    const restored = await openService(work, [ '--opencode-fixture', fixture ], {
      role: 'command', contextId: 'ctx-fixture-config', restoreFile,
    })

    try {
      const v = await restored.request('view')
      const restoredModelView = findView(v.view, created.session_id)

      check(restoredModelView &&
        restoredModelView.external.model === 'claude-sonnet-4' &&
        restoredModelView.external.provider === 'anthropic' &&
        restoredModelView.external.variant === 'high' &&
        restoredModelView.external.agent === 'planner',
        'restored created view lost model fields: ' +
        JSON.stringify(v.view.views.map(x => x.external)))
      const st = await restored.request('code-config', {
        action: 'status', session: created.session_id,
      })

      check(st.ok === true && st.agent === 'planner' &&
        st.model === 'claude-sonnet-4' && st.provider === 'anthropic' &&
        st.variant === 'high',
        'restored status mismatch: ' + JSON.stringify(st).slice(0, 300))
    }
    finally {
      await closeService(restored)
    }

    // Backwards-compatible restore: remove additive fields and reload.
    const oldRestore = JSON.parse(Fs.readFileSync(restoreFile, 'utf8'))

    for (const v of oldRestore.views || []) {
      if (v.external) {
        delete v.external.model
        delete v.external.provider
        delete v.external.variant
      }
    }
    for (const s of oldRestore.domain && oldRestore.domain.sessions || []) {
      delete s.model
      delete s.provider
      delete s.variant
    }
    const oldRestorePath = Path.join(tempRoot, 'old-restore.json')

    Fs.writeFileSync(oldRestorePath, JSON.stringify(oldRestore), 'utf8')
    Fs.chmodSync(oldRestorePath, 0o600)
    const compat = await openService(work, [ '--opencode-fixture', fixture ], {
      role: 'command', contextId: 'ctx-fixture-config', restoreFile: oldRestorePath,
    })

    try {
      const v = await compat.request('view')
      const oldView = findView(v.view, created.session_id)

      check(v.ok === true && oldView &&
        oldView.external.model === undefined &&
        oldView.external.provider === undefined &&
        oldView.external.variant === undefined &&
        oldView.external.agent === 'planner',
        'old restore compatibility mismatch: ' +
        JSON.stringify(v.view.views.map(x => x.external)))
    }
    finally {
      await closeService(compat)
    }
    console.log('opencode-code-config-check: PASS fixture catalog/switch/events/status/create/restore')
  }
  finally {
    await closeService(svc)
  }
}

async function testRoleAndNoAdapter(tempRoot) {
  const work = Path.join(tempRoot, 'role-work')
  const fixture = Path.join(tempRoot, 'role.events.jsonl')

  Fs.mkdirSync(work, { recursive: true })
  writeFixture(fixture, [ { type: 'server.connected', data: {} } ])

  const noAdapter = await openService(work, [], { contextId: 'ctx-no-adapter-cfg' })

  try {
    const before = await noAdapter.request('state')
    const r = await noAdapter.request('code-config', { action: 'list' })

    check(r.ok === false && r.code === 'code_unavailable' &&
      r.seq === before.seq && r.op === 'code-config',
      'no adapter list mismatch: ' + JSON.stringify(r).slice(0, 300))
    const after = await noAdapter.request('state')

    check(after.state === before.state && after.frame === before.frame &&
      after.seq === before.seq,
      'no adapter code-config mutated state')
  }
  finally {
    await closeService(noAdapter)
  }

  const ro = await openService(work, [ '--opencode-fixture', fixture ], {
    role: 'read-only', contextId: 'ctx-ro-config',
  })

  try {
    const before = await ro.request('state')

    for (const fields of [
      { action: 'list' },
      { action: 'status', session: 'ses_x' },
      { action: 'agent', agent: 'build', session: 'ses_x' },
    ]) {
      const r = await ro.request('code-config', fields)

      check(r.ok === false && r.code === 'capability_denied' &&
        r.role === 'read-only' && r.op === 'code-config' &&
        r.seq === before.seq,
        'read-only denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    const after = await ro.request('state')

    check(after.state === before.state && after.frame === before.frame &&
      after.seq === before.seq,
      'read-only code-config mutated state')
  }
  finally {
    await closeService(ro)
  }

  const empty = await openService(work, [ '--opencode-fixture', fixture ], {
    contextId: 'ctx-empty-config',
  })

  try {
    const st = await empty.request('code-config', { action: 'status' })

    check(st.ok === false && st.code === 'session_required',
      'no focused session status mismatch: ' + JSON.stringify(st).slice(0, 300))
    const ag = await empty.request('code-config', {
      action: 'agent', agent: 'build',
    })

    check(ag.ok === false && ag.code === 'session_required',
      'no focused session agent mismatch: ' + JSON.stringify(ag).slice(0, 300))
  }
  finally {
    await closeService(empty)
  }
  console.log('opencode-code-config-check: PASS no-adapter/read-only/no-session structured errors')
}

function startMockOpenCode(token, work) {
  const sockets = new Set()
  const requests = []
  const creates = []
  let sseRes = null
  let mode = 'ok'
  let createdSeq = 0
  const server = Http.createServer((req, res) => {
    const auth = req.headers.authorization || ''
    const url = new URL(req.url, 'http://127.0.0.1')
    let raw = ''

    req.on('data', chunk => { raw += chunk })
    req.on('end', () => {
      const item = {
        method: req.method, path: url.pathname,
        query: url.searchParams.get('location[directory]'), auth, raw,
      }

      requests.push(item)
      if (auth !== 'Bearer ' + token) {
        res.writeHead(401, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ error: 'unauthorized ' + token }))
        return
      }
      const p = url.pathname

      if (req.method === 'GET' && p === '/api/event') {
        res.writeHead(200, {
          'content-type': 'text/event-stream', 'cache-control': 'no-cache',
          connection: 'keep-alive',
        })
        res.write('data: ' + JSON.stringify({ type: 'server.connected', data: {} }) + '\n\n')
        sseRes = res
        res.on('close', () => { if (sseRes === res) sseRes = null })
        return
      }
      if (req.method === 'GET' && p === '/api/session') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: [] }))
        return
      }
      if (req.method === 'GET' && p === '/api/agent') {
        if (mode === 'agent-503') {
          res.writeHead(503, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'agent catalog unavailable ' + token }))
          return
        }
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ location: work, data: [
          { id: 'build', name: 'Build', mode: 'primary', hidden: false },
          { id: 'planner', name: 'Planner', mode: 'primary', hidden: false },
          { id: 'explore', name: 'Explore', mode: 'subagent', hidden: true },
        ] }))
        return
      }
      if (req.method === 'GET' && p === '/api/provider') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ location: work, data: [
          { id: 'openai', name: 'OpenAI' },
          { id: 'anthropic', name: 'Anthropic' },
        ] }))
        return
      }
      if (req.method === 'GET' && p === '/api/model') {
        if (mode === 'model-503') {
          res.writeHead(503, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'model catalog unavailable ' + token }))
          return
        }
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ location: work, data: [
          { id: 'gpt-5', modelID: 'gpt-5', providerID: 'openai', name: 'GPT-5',
            variants: [ { id: 'low' }, { id: 'medium' } ], status: 'active', enabled: true },
          { id: 'claude-sonnet-4', modelID: 'claude-sonnet-4',
            providerID: 'anthropic', name: 'Claude Sonnet 4',
            variants: [ { id: 'low' }, { id: 'high' } ], status: 'active', enabled: true },
        ] }))
        return
      }
      if (req.method === 'POST' && p === '/api/session') {
        creates.push({ auth, raw })
        let body = null

        try { body = raw ? JSON.parse(raw) : null } catch {}
        createdSeq++
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: {
          id: 'ses_http_' + createdSeq, title: body && body.title || '',
        } }))
        return
      }
      if (req.method === 'POST' && p.endsWith('/agent')) {
        if (mode === 'agent-404') {
          res.writeHead(404, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'agent missing token=' + token }))
          return
        }
        res.writeHead(204)
        res.end()
        return
      }
      if (req.method === 'POST' && p.endsWith('/model')) {
        if (mode === 'model-400') {
          res.writeHead(400, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'variant unsupported token=' + token }))
          return
        }
        if (mode === 'model-503') {
          res.writeHead(503, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'model unavailable token=' + token }))
          return
        }
        res.writeHead(204)
        res.end()
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/')) {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: [] }))
        return
      }
      res.writeHead(404, { 'content-type': 'application/json' })
      res.end(JSON.stringify({ error: 'not found' }))
    })
  })
  server.on('connection', sock => {
    sockets.add(sock)
    sock.on('close', () => sockets.delete(sock))
  })
  return {
    server,
    requests,
    creates,
    setMode(m) { mode = m },
    hasSSE() { return sseRes != null },
    async close() {
      if (sseRes) {
        try { sseRes.end() } catch {}
        sseRes = null
      }
      for (const s of sockets)
        try { s.destroy() } catch {}
      await new Promise(resolve => server.close(() => resolve()))
    },
  }
}

async function testHTTP(tempRoot) {
  const work = Path.join(tempRoot, 'http-work')
  const token = 'tok-code-config-secret-123'
  const restoreFile = Path.join(tempRoot, 'http-restore.json')

  Fs.mkdirSync(work, { recursive: true })
  const mock = startMockOpenCode(token, Path.resolve(work))
  await new Promise(resolve => mock.server.listen(0, '127.0.0.1', resolve))
  const port = mock.server.address().port
  const baseURL = 'http://127.0.0.1:' + port
  const svc = await openService(work, [
    '--opencode-url', baseURL, '--opencode-token-env', 'TRICH_MOCK_TOKEN',
  ], {
    role: 'command',
    contextId: 'ctx-http-config',
    restoreFile,
    env: { TRICH_MOCK_TOKEN: token },
  })

  try {
    const before = await svc.request('state')
    const list = await svc.request('code-config', { action: 'list' })

    check(list.ok === true && list.agents.length === 3 &&
      list.agents[2].hidden === true &&
      list.models.length === 2 &&
      list.models[0].variants.join(',') === 'low,medium' &&
      list.models[1].variants.join(',') === 'low,high',
      'http service list mismatch: ' + JSON.stringify(list).slice(0, 500))
    const agentReq = mock.requests.find(r => r.method === 'GET' &&
      r.path === '/api/agent')
    const modelReq = mock.requests.find(r => r.method === 'GET' &&
      r.path === '/api/model')

    check(agentReq && modelReq, 'mock missing catalog GET requests')
    check(agentReq.query === Path.resolve(work) &&
      modelReq.query === Path.resolve(work),
      'catalog location query mismatch: ' +
      JSON.stringify({ agent: agentReq.query, model: modelReq.query }))
    check(agentReq.auth === 'Bearer ' + token &&
      modelReq.auth === 'Bearer ' + token,
      'catalog auth header missing')

    const created = await svc.request('code-session', {
      action: 'create', title: 'HTTP Session', agent: 'build',
      base_seq: before.seq,
    })

    check(created.ok === true && created.session_id === 'ses_http_1' &&
      created.agent === 'build',
      'http create mismatch: ' + JSON.stringify(created).slice(0, 400))
    const viewId = created.view_id
    const createdView = findView(created.view, 'ses_http_1')

    check(createdView && createdView.external.agent === 'build',
      'http created view mismatch')

    const swAgent = await svc.request('code-config', {
      action: 'agent', agent: 'planner', session: 'ses_http_1',
      base_seq: created.seq,
    })

    check(swAgent.ok === true && swAgent.agent === 'planner' &&
      swAgent.seq === created.seq + 1,
      'http switch agent service mismatch: ' +
      JSON.stringify(swAgent).slice(0, 400))
    const swAgentReq = mock.requests.filter(r => r.method === 'POST' &&
      r.path === '/api/session/ses_http_1/agent').pop()

    check(swAgentReq && swAgentReq.auth === 'Bearer ' + token &&
      swAgentReq.raw === '{"agent":"planner"}',
      'http switch agent request mismatch: ' + JSON.stringify(swAgentReq))
    check(findView(swAgent.view, 'ses_http_1').external.agent === 'planner',
      'http switch agent view not updated')

    const swModel = await svc.request('code-config', {
      action: 'model', model: 'claude-sonnet-4', provider: 'anthropic',
      variant: 'high', view: viewId, base_seq: swAgent.seq,
    })

    check(swModel.ok === true && swModel.model === 'claude-sonnet-4' &&
      swModel.provider === 'anthropic' && swModel.variant === 'high' &&
      swModel.seq === swAgent.seq + 1,
      'http switch model service mismatch: ' +
      JSON.stringify(swModel).slice(0, 400))
    const swModelReq = mock.requests.filter(r => r.method === 'POST' &&
      r.path === '/api/session/ses_http_1/model').pop()

    check(swModelReq && swModelReq.auth === 'Bearer ' + token &&
      swModelReq.raw === '{"model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}',
      'http switch model request body mismatch: ' + JSON.stringify(swModelReq))
    check(findView(swModel.view, 'ses_http_1').external.model === 'claude-sonnet-4' &&
      findView(swModel.view, 'ses_http_1').external.variant === 'high',
      'http switch model view not updated')

    // Errors are structured, sanitized, and do not mutate state/seq.
    const seq = swModel.seq
    const viewJson = JSON.stringify(swModel.view)

    mock.setMode('model-400')
    const variantErr = await svc.request('code-config', {
      action: 'model', model: 'claude-sonnet-4', provider: 'anthropic',
      variant: 'bogus', session: 'ses_http_1', base_seq: seq,
    })

    check(variantErr.ok === false && variantErr.code === 'variant_unsupported' &&
      variantErr.seq === seq,
      'http variant error mismatch: ' + JSON.stringify(variantErr).slice(0, 400))
    check(JSON.stringify(variantErr).includes(token) === false,
      'http variant error leaked token')

    mock.setMode('model-503')
    const modelErr = await svc.request('code-config', {
      action: 'model', model: 'gpt-5', provider: 'openai',
      session: 'ses_http_1', base_seq: seq,
    })

    check(modelErr.ok === false && modelErr.code === 'model_unavailable' &&
      modelErr.seq === seq,
      'http model 503 mismatch: ' + JSON.stringify(modelErr).slice(0, 400))
    const listErr = await svc.request('code-config', { action: 'list', kind: 'models' })

    check(listErr.ok === false && listErr.code === 'model_unavailable' &&
      listErr.seq === seq,
      'http list model 503 mismatch: ' + JSON.stringify(listErr).slice(0, 400))

    mock.setMode('agent-404')
    const agentErr = await svc.request('code-config', {
      action: 'agent', agent: 'bogus', session: 'ses_http_1', base_seq: seq,
    })

    check(agentErr.ok === false && agentErr.code === 'agent_not_found' &&
      agentErr.seq === seq,
      'http agent 404 mismatch: ' + JSON.stringify(agentErr).slice(0, 400))
    for (const err of [ variantErr, modelErr, listErr, agentErr ])
      check(JSON.stringify(err).includes(token) === false,
        'http error leaked token: ' + JSON.stringify(err).slice(0, 300))

    mock.setMode('agent-503')
    const agentListErr = await svc.request('code-config', {
      action: 'list', kind: 'agents',
    })

    check(agentListErr.ok === false &&
      (agentListErr.code === 'adapter_error' || agentListErr.code === 'model_unavailable') &&
      agentListErr.seq === seq && JSON.stringify(agentListErr).includes(token) === false,
      'http agent list error mismatch: ' + JSON.stringify(agentListErr).slice(0, 400))

    const providerList = await svc.request('code-config', {
      action: 'list', kind: 'providers',
    })

    check(providerList.ok === true && providerList.providers.length === 2 &&
      providerList.providers[0].id === 'openai' &&
      providerList.providers[1].id === 'anthropic',
      'http provider list mismatch: ' + JSON.stringify(providerList).slice(0, 400))
    const providerModels = await svc.request('code-config', {
      action: 'list', kind: 'models', provider: 'openai',
    })

    check(providerModels.ok === true && providerModels.provider === 'openai' &&
      providerModels.models.length === 1 &&
      providerModels.models[0].id === 'gpt-5',
      'http provider models filter mismatch: ' +
      JSON.stringify(providerModels).slice(0, 400))

    mock.setMode('ok')
    const stateAfterErr = await svc.request('state')

    check(stateAfterErr.seq === seq && JSON.stringify(stateAfterErr.view) === viewJson,
      'http errors mutated view/state')

    // Create with model calls create then switchModel with chosen fields.
    const createsBefore = mock.creates.length
    const createWithModel = await svc.request('code-session', {
      action: 'create', title: 'HTTP Model', agent: 'planner',
      model: 'gpt-5', provider: 'openai', variant: 'medium',
      base_seq: stateAfterErr.seq,
    })

    check(createWithModel.ok === true && createWithModel.session_id === 'ses_http_2' &&
      createWithModel.model === 'gpt-5' && createWithModel.provider === 'openai' &&
      createWithModel.variant === 'medium',
      'http create with model mismatch: ' +
      JSON.stringify(createWithModel).slice(0, 500))
    const createReqModel = mock.requests.filter(r => r.method === 'POST' &&
      r.path === '/api/session/ses_http_2/model').pop()

    check(createReqModel && createReqModel.raw ===
      '{"model":{"id":"gpt-5","providerID":"openai","variant":"medium"}}',
      'http create model switch request mismatch: ' + JSON.stringify(createReqModel))
    check(findView(createWithModel.view, 'ses_http_2').external.model === 'gpt-5' &&
      findView(createWithModel.view, 'ses_http_2').external.variant === 'medium',
      'http create model view mismatch')

    // Invalid model on create is rejected before POST /api/session.
    const createsNow = mock.creates.length
    const badCreate = await svc.request('code-session', {
      action: 'create', title: 'No Create', model: 'nope', provider: 'openai',
      base_seq: createWithModel.seq,
    })

    check(badCreate.ok === false && badCreate.code === 'model_not_found' &&
      badCreate.seq === createWithModel.seq && mock.creates.length === createsNow &&
      mock.creates.length === createsBefore + 1,
      'http invalid create reached create endpoint: ' +
      JSON.stringify(badCreate).slice(0, 300))

    const stateFinal = await svc.request('state')

    check(stateFinal.state === before.state && stateFinal.frame === before.frame,
      'http code-config ops changed canonical .state/.frame')
    const saved = await svc.request('restore-save')

    check(saved.ok === true, 'http restore-save failed')
    const restoreText = Fs.readFileSync(restoreFile, 'utf8')

    check(restoreText.includes(token) === false,
      'restore file leaked token')
    const restoreObj = JSON.parse(restoreText)
    const httpView = (restoreObj.views || []).find(v => v.external &&
      v.external.session_id === 'ses_http_2')
    const httpDom = (restoreObj.domain && restoreObj.domain.sessions || [])
      .find(s => s.id === 'ses_http_2')

    check(httpView && httpView.external.model === 'gpt-5' &&
      httpView.external.provider === 'openai' &&
      httpView.external.variant === 'medium' &&
      httpView.external.agent === 'planner' &&
      httpDom && httpDom.model === 'gpt-5' &&
      httpDom.provider === 'openai' && httpDom.variant === 'medium',
      'http restore missing model fields: ' + restoreText.slice(0, 1500))
    await svc.s.close()
    check(svc.s.stderr.includes(token) === false,
      'http service stderr leaked token')
    console.log('opencode-code-config-check: PASS HTTP catalog/switch/create/auth/redaction/errors')
  }
  finally {
    await closeService(svc)
    await mock.close()
  }
}

async function main() {
  const tempRoot = Fs.mkdtempSync(Path.join(Os.tmpdir(), 'trich-code-config-'))

  try {
    await testFixture(tempRoot)
    await testRoleAndNoAdapter(tempRoot)
    await testHTTP(tempRoot)
    console.log('opencode-code-config-check: PASS all code-config checks')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('opencode-code-config-check: FAIL ' + (err && err.stack || err))
  Process.exit(1)
})
