#!/usr/bin/env node

// M4-T1 real opencode server smoke test + orchestration.
//
// Starts a real local `opencode serve` process (opencode v2.4.4) under an
// isolated HOME/XDG tree and drives the native Go context service through its
// live HTTP/SSE opencode adapter (`--opencode-url` + `--opencode-token-env`).
// No Docker/Podman is required in this container; the real-container path is
// the same orchestration with a containerized opencode URL. Tool output/diff
// events require a configured model provider and are covered deterministically
// by m4/fixtures + combined-host.sh and the mock v2 checks in
// check.mjs; this script prints an honest report of what was exercised on the
// real server.

import { spawn } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { ContextSession } from '../agent-cli/context-session.mjs'
import {
  apiRequest, authEnvValue, startOpenCodeServer,
} from './opencode-launch.mjs'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(here, '..')
const wrapper = Path.join(repoRoot, 'logic-go', 'trich-service')

function check(cond, message) {
  if (!cond)
    throw new Error(message)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

async function waitUntil(fn, description, timeoutMs = 6000, intervalMs = 50) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    let v

    try {
      v = await fn()
    }
    catch {
      v = false
    }
    if (v)
      return v
    if (Date.now() >= deadline)
      throw new Error('timed out waiting for ' + description)
    await sleep(intervalMs)
  }
}

function findSessionView(view, sessionId) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'external-stream' && v.external &&
                              v.external.session_id === sessionId) || null
}

function findEditable(view, name) {
  if (!view || !Array.isArray(view.views))
    return null
  return view.views.find(v => v.kind === 'editable' && v.buffer &&
                              v.buffer.name === name) || null
}

async function readView(c) {
  const r = await c.request({ v: 1, op: 'view' })

  check(r.ok === true, 'view failed: ' + JSON.stringify(r).slice(0, 300))
  return r
}

async function op(c, op, extra = {}) {
  let req = { v: 1, op, ...extra }

  for (let attempt = 0; attempt < 25; attempt++) {
    const r = await c.request(req)

    if (r.ok === true)
      return r
    if (r.code === 'conflict' && r.current_seq != null &&
        req.base_seq !== undefined) {
      // Live SSE snapshots advance seq between readView and mutation; retry
      // against the service's reported current seq.
      req = { ...req, base_seq: r.current_seq }
      await sleep(20)
      continue
    }
    check(false, op + ' failed: ' + JSON.stringify(r).slice(0, 500))
  }
  check(false, op + ' kept conflicting against live event stream')
}

class Service {
  constructor(args, env, label) {
    this.label = label
    this.stdout = ''
    this.stderr = ''
    this.exitInfo = null
    this.proc = spawn(wrapper, args, { env, stdio: [ 'ignore', 'pipe', 'pipe' ] })
    this.proc.stdout.setEncoding('utf8')
    this.proc.stderr.setEncoding('utf8')
    this.proc.stdout.on('data', d => { this.stdout += d })
    this.proc.stderr.on('data', d => { this.stderr += d })
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }
  kill(signal = 'SIGTERM') {
    if (this.exitInfo == null)
      this.proc.kill(signal)
  }
  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    const t = setTimeout(() => {
      if (this.exitInfo == null)
        this.proc.kill('SIGKILL')
    }, timeoutMs)
    const r = await this.exitPromise

    clearTimeout(t)
    return r
  }
}

async function startService(baseArgs, env, label, runtimeDir) {
  const socketPath = Path.join(runtimeDir, 'context.sock')
  const tokenPath = Path.join(runtimeDir, 'token')
  const svc = new Service(baseArgs, env, label)

  try {
    await waitUntil(() => Fs.existsSync(socketPath) && Fs.existsSync(tokenPath),
      label + ' socket/token', 6000, 20)
  }
  catch (err) {
    svc.kill('SIGKILL')
    await svc.waitExit()
    throw new Error(err.message + ' stderr=' + svc.stderr.trim().slice(0, 500))
  }
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  return { svc, socketPath, tokenPath, token }
}

async function connect(socketPath, token, role) {
  const c = new ContextSession({ socket: socketPath, token, role, timeoutMs: 10000 })

  await c.ready()
  const hello = await c.request({ v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1, role, token })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  return { c, hello }
}

function messageTexts(r) {
  const list = r.json && r.json.data
  if (!Array.isArray(list))
    return []
  const out = []
  for (const m of list) {
    if (m.type === 'user' || m.type === 'synthetic' || m.type === 'system') {
      if (typeof m.text === 'string')
        out.push(m.text)
      if (m.payload && typeof m.payload.text === 'string')
        out.push(m.payload.text)
    }
  }
  return out
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : '/tmp'
  const root = Fs.mkdtempSync(Path.join(tmpBase, 'trich-m4-real-'))
  const work = Path.join(root, 'work')
  const stateDir = Path.join(root, 'opencode')
  const runtime1 = Path.join(root, 'runtime1')
  const runtime2 = Path.join(root, 'runtime2')
  const restorePath = Path.join(root, 'restore.json')
  const report = {
    mode: 'real-opencode-server-process',
    server: null,
    exercised: {},
    gaps: [],
  }
  let srv = null
  let c1 = null
  let c2 = null
  let svc1 = null
  let svc2 = null

  try {
    Fs.mkdirSync(work, { recursive: true })
    Fs.writeFileSync(Path.join(work, 'parser.go'),
      'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n', 'utf8')
    Fs.writeFileSync(Path.join(work, 'notes.txt'), 'real notes\n', 'utf8')
    Fs.mkdirSync(runtime1, { recursive: true, mode: 0o700 })
    Fs.mkdirSync(runtime2, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime1, 0o700)
    Fs.chmodSync(runtime2, 0o700)

    // Start the real server and verify its Basic auth gate.
    srv = await startOpenCodeServer({ work, stateDir, timeoutMs: 20000, permissionAsk: true })
    report.server = {
      version: srv.info.version, url: srv.base, isolated_home: true,
      auth: 'HTTP Basic (opencode:<password>)', password_file_mode:
        (Fs.statSync(srv.passwordFile).mode & 0o777).toString(8),
    }
    check((Fs.statSync(srv.passwordFile).mode & 0o777) === 0o600,
      'opencode password file not 0600')
    const unauth = await fetch(srv.base + '/api/info')
    const unauthText = await unauth.text()

    check(unauth.status === 401, 'real opencode server accepted an unauthenticated request: ' + unauth.status)
    report.exercised.auth_required = true
    void unauthText

    const api = (method, path, body) => apiRequest(srv.base, srv.auth, method, path, body)

    // Pre-create a main session + child before the context service starts, so
    // fresh-attach discovery and session/subagent lane adoption are exercised.
    const mainRes = await api('POST', '/api/session', {
      location: { directory: work }, title: 'M4 Real Main', agent: 'build',
    })

    check(mainRes.status === 200 && mainRes.json?.data?.id,
      'real session create failed: ' + mainRes.text.slice(0, 300))
    const mainID = mainRes.json.data.id
    const childRes = await api('POST', '/api/session', {
      location: { directory: work }, parentID: mainID,
      title: 'M4 Real Child', agent: 'explore',
    })

    check(childRes.status === 200 && childRes.json?.data?.id,
      'real child session create failed: ' + childRes.text.slice(0, 300))
    const childID = childRes.json.data.id

    // Context service #1 with live HTTP/SSE adapter.
    const env1 = { ...process.env, M4_OPENCODE_AUTH: authEnvValue(srv.password) }
    const common1 = [
      '--service', 'socket', '--runtime-dir', runtime1, '--work', work,
      '--context-id', 'ctx-m4-real', '--role', 'command',
      '--subscribe-queue', '16', '--response-queue', '64',
      '--opencode-url', srv.base, '--opencode-token-env', 'M4_OPENCODE_AUTH',
      '--restore-file', restorePath,
    ]
    svc1 = await startService(common1, env1, 'm4-real-svc1', runtime1)
    ;({ c: c1 } = await connect(svc1.socketPath, svc1.token, 'command'))
    const first = await readView(c1)

    await c1.request({ v: 1, op: 'subscribe', since_seq: first.seq })

    // Explicitly attach the pre-existing workspace sessions; startup never
    // auto-imports stored sessions.
    const attachStart = await readView(c1)
    const attachMain = await op(c1, 'code-session', {
      action: 'attach', session: mainID, base_seq: attachStart.seq,
    })

    check(attachMain.attached === true && attachMain.session_id === mainID,
      'real explicit attach main failed: ' + JSON.stringify(attachMain).slice(0, 300))
    const attachChild = await op(c1, 'code-session', {
      action: 'attach', session: childID, base_seq: attachMain.seq,
    })

    check(attachChild.attached === true && attachChild.session_id === childID,
      'real explicit attach child failed: ' + JSON.stringify(attachChild).slice(0, 300))
    let view = await waitUntil(async () => {
      const r = await readView(c1)
      const m = findSessionView(r.view, mainID)
      const ch = findSessionView(r.view, childID)
      return m && ch ? r.view : null
    }, 'real explicit attach main+child views')
    const mainView = findSessionView(view, mainID)
    const childView = findSessionView(view, childID)

    check(mainView.external.lane === 'main' && mainView.external.title === 'M4 Real Main',
      'real main lane/title mismatch: ' + JSON.stringify(mainView.external).slice(0, 300))
    check(mainView.external.status !== 'error' && !mainView.external.reattach,
      'real main view unexpected state: ' + JSON.stringify(mainView.external).slice(0, 800))
    check(childView.external.lane === 'subagent' &&
          childView.external.parent_session_id === mainID &&
          childView.external.title === 'M4 Real Child',
          'real child lane/parent/title mismatch: ' + JSON.stringify(childView.external).slice(0, 300))
    report.exercised.explicit_session_attach = true
    report.exercised.subagent_lane = true

    // Live SSE discovery: create a second child after service start; it must
    // appear from the live session.created event, not from startup discovery.
    const liveRes = await api('POST', '/api/session', {
      location: { directory: work }, parentID: mainID,
      title: 'M4 Real Live Child', agent: 'explore',
    })

    check(liveRes.status === 200 && liveRes.json?.data?.id,
      'real live child create failed')
    const liveID = liveRes.json.data.id

    view = await waitUntil(async () => {
      const r = await readView(c1)
      return findSessionView(r.view, liveID) ? r.view : null
    }, 'real live SSE session.created child view')
    check(findSessionView(view, liveID).external.lane === 'subagent',
      'real live child lane mismatch')
    report.exercised.live_session_created = true

    // Prompt + steer + interrupt through the real v2 API.
    let cur = await readView(c1)
    const prompt = await op(c1, 'code-prompt', {
      session: mainID, text: 'real queue prompt m4', base_seq: cur.seq,
    })

    check(prompt.adapter === 'http-opencode' && prompt.delivery === 'queue',
      'real prompt adapter/delivery mismatch: ' + JSON.stringify(prompt).slice(0, 300))
    await waitUntil(async () => {
      const r = await api('GET', '/api/session/' + mainID + '/message?limit=100&order=asc')
      return messageTexts(r).some(t => t.includes('real queue prompt m4'))
    }, 'real prompt persisted in server messages')
    report.exercised.prompt = true

    cur = await readView(c1)
    const steer = await op(c1, 'code-steer', {
      session: mainID, text: 'real steer prompt m4', base_seq: cur.seq,
    })

    check(steer.delivery === 'steer', 'real steer delivery mismatch')
    await waitUntil(async () => {
      const r = await api('GET', '/api/session/' + mainID + '/message?limit=100&order=asc')
      return messageTexts(r).some(t => t.includes('real steer prompt m4'))
    }, 'real steer persisted in server messages')
    report.exercised.steer = true

    cur = await readView(c1)
    const intr = await op(c1, 'code-interrupt', { session: mainID, base_seq: cur.seq })

    check(typeof intr.interrupted === 'boolean', 'real interrupt response missing interrupted boolean')
    report.exercised.interrupt = true

    // Real form/question event + answer/cancel through the service.
    const formID = 'frm_m4_real'
    const formRes = await api('POST', '/api/session/' + mainID + '/form', {
      id: formID, title: 'M4 scope question',
      fields: [ {
        key: 'scope', title: 'Scope', description: 'Which files?', type: 'string',
        options: [ { value: 'all', label: 'All', description: 'All' },
                   { value: 'changed', label: 'Changed', description: 'Changed' } ],
      } ],
    })

    check(formRes.status === 200, 'real form create failed: ' + formRes.text.slice(0, 300))
    view = await waitUntil(async () => {
      const r = await readView(c1)
      const m = findSessionView(r.view, mainID)
      return m.external.pending_question && m.external.pending_question.id === formID ? r.view : null
    }, 'real form question visible in Code view')
    cur = await readView(c1)
    const ans = await op(c1, 'code-question', {
      session: mainID, form_id: formID, answer: { scope: 'all' }, base_seq: cur.seq,
    })

    check(ans.action === 'session.form.reply', 'real form reply action mismatch')
    await waitUntil(async () => {
      const r = await api('GET', '/api/session/' + mainID + '/form')
      return Array.isArray(r.json?.data) && r.json.data.length == 0
    }, 'real form replied cleared server list')
    view = (await readView(c1)).view
    check(!findSessionView(view, mainID).external.pending_question,
      'real form pending_question not cleared in view')
    report.exercised.question_reply = true

    const cancelID = 'frm_m4_cancel'
    const cancelCreate = await api('POST', '/api/session/' + mainID + '/form', {
      id: cancelID, title: 'M4 cancel question',
      fields: [ { key: 'scope', title: 'Scope', description: 'Which?', type: 'string',
                 options: [ { value: 'all', label: 'All', description: 'All' } ] } ],
    })

    check(cancelCreate.status === 200, 'real cancel form create failed')
    await waitUntil(async () => {
      const r = await readView(c1)
      const m = findSessionView(r.view, mainID)
      return m.external.pending_question && m.external.pending_question.id === cancelID
    }, 'real cancel form visible')
    cur = await readView(c1)
    const cancelled = await op(c1, 'code-question', {
      session: mainID, form_id: cancelID, cancel: true, base_seq: cur.seq,
    })

    check(cancelled.action === 'session.form.cancel', 'real form cancel action mismatch: ' + JSON.stringify(cancelled).slice(0, 400))
    await waitUntil(async () => {
      const r = await api('GET', '/api/session/' + mainID + '/form')
      return Array.isArray(r.json?.data) && r.json.data.length == 0
    }, 'real form cancel cleared server list')
    report.exercised.question_cancel = true

    // Real permission endpoint shape/preflight. A pending ask normally comes
    // from a model tool call; without provider credentials the preflight can
    // return allow/deny directly. Exercise the full answer path if the server
    // does raise an ask, otherwise report the gap honestly.
    const permRes = await api('POST', '/api/session/' + mainID + '/permission', {
      id: 'perm_m4_real', action: 'bash', resources: [ 'echo m4' ],
      source: { type: 'tool', id: 'src_m4', messageID: 'msg_m4', callID: 'call_m4' },
      metadata: { callID: 'call_m4' },
    })

    check(permRes.status === 200 && permRes.json?.data?.id === 'perm_m4_real',
      'real permission preflight failed: ' + permRes.text.slice(0, 300))
    report.exercised.permission_preflight = true
    report.permission_effect = permRes.json.data.effect
    if (permRes.json.data.effect === 'ask') {
      await waitUntil(async () => {
        const r = await readView(c1)
        const m = findSessionView(r.view, mainID)
        return m.external.pending_permission && m.external.pending_permission.id === 'perm_m4_real'
      }, 'real pending permission visible')
      cur = await readView(c1)
      await op(c1, 'code-permission', {
        session: mainID, request_id: 'perm_m4_real', decision: 'once', base_seq: cur.seq,
      })
      report.exercised.permission_answer = true
    }
    else {
      report.gaps.push('real pending permission ask not raised without a model tool call (preflight effect=' + permRes.json.data.effect + '); permission answer path covered by fixture + mock v2 server')
    }

    // Real synthetic message + history for reattach.
    const synRes = await api('POST', '/api/session/' + mainID + '/synthetic', {
      text: 'real synthetic note m4', description: 'm4 note',
    })

    check(synRes.status === 200, 'real synthetic create failed: ' + synRes.text.slice(0, 200))
    await waitUntil(async () => {
      const r = await api('GET', '/api/session/' + mainID + '/message?limit=100&order=asc')
      return messageTexts(r).some(t => t.includes('real synthetic note m4'))
    }, 'real synthetic persisted in server messages')

    // Combined editor path in the same context: open/search/edit/save a file
    // while the real Code session views stay live and reattachable.
    cur = await readView(c1)
    const opened = await op(c1, 'open-file', {
      path: 'parser.go', line: 2, col: 1, base_seq: cur.seq,
    })

    check(findEditable(opened.view, 'parser.go') != null, 'real smoke open-file missing editable view')
    cur = await readView(c1)
    await op(c1, 'apply', { event: [ 'type', '// m4 real edit\n' ], base_seq: cur.seq })
    cur = await readView(c1)
    await op(c1, 'save', { base_seq: cur.seq })
    check(Fs.readFileSync(Path.join(work, 'parser.go'), 'utf8').includes('// m4 real edit'),
      'real smoke edit/save did not write parser.go')
    report.exercised.file_edit_save = true

    // Save restore with Code views + file buffer, then stop the context only.
    const saved = await op(c1, 'restore-save')
    void saved
    check(Fs.existsSync(restorePath), 'real smoke restore file missing')
    check((Fs.statSync(restorePath).mode & 0o777) === 0o600,
      'real smoke restore file mode not 0600')
    const restoreText = Fs.readFileSync(restorePath, 'utf8')

    check(restoreText.includes('M4 Real Main') && restoreText.includes('parser.go'),
      'real smoke restore file missing session/file refs')
    check(!restoreText.includes(srv.password) && !restoreText.includes(srv.auth.slice(6)) &&
          !restoreText.includes(svc1.token),
      'real smoke secret leaked into restore file')

    await c1.request({ v: 1, op: 'quit' })
    await c1.close()
    c1 = null
    const ex1 = await svc1.svc.waitExit()

    check(ex1.code === 0, 'real smoke service1 quit exit ' + JSON.stringify(ex1))

    // The opencode server (agent container stand-in) survives context stop.
    const alive = await api('GET', '/api/session/' + mainID)

    check(alive.status === 200 && alive.json?.data?.id === mainID,
      'real opencode session did not survive context restart')
    check(srv.child.exitCode == null, 'real opencode server exited during context restart')
    report.exercised.container_survives_context_restart = true

    // Context service #2: restore first frame pending, then async HTTP reattach
    // and history reload from the live server.
    const env2 = { ...process.env, M4_OPENCODE_AUTH: authEnvValue(srv.password) }
    const common2 = [
      '--service', 'socket', '--runtime-dir', runtime2, '--work', work,
      '--context-id', 'ctx-m4-real', '--role', 'command',
      '--subscribe-queue', '16', '--response-queue', '64',
      '--opencode-url', srv.base, '--opencode-token-env', 'M4_OPENCODE_AUTH',
      '--restore-file', restorePath,
      '--opencode-reattach-delay', '150', '--opencode-reattach-timeout', '4000',
    ]
    svc2 = await startService(common2, env2, 'm4-real-svc2', runtime2)
    ;({ c: c2 } = await connect(svc2.socketPath, svc2.token, 'command'))
    const restored = await readView(c2)
    const restoredMain = findSessionView(restored.view, mainID)

    check(restoredMain && restoredMain.external.reattach === 'pending',
      'real restore first frame did not mark Code session pending')
    check(findEditable(restored.view, 'parser.go') != null &&
          findEditable(restored.view, 'parser.go').buffer.text.includes('// m4 real edit'),
          'real restore first frame missing edited parser.go')
    report.exercised.restore_first_frame_pending = true
    await c2.request({ v: 1, op: 'subscribe', since_seq: restored.seq })

    view = await waitUntil(async () => {
      const r = await readView(c2)
      const m = findSessionView(r.view, mainID)
      const ch = findSessionView(r.view, childID)
      const lv = findSessionView(r.view, liveID)
      return m && ch && lv &&
        m.external.reattach === 'attached' &&
        ch.external.reattach === 'attached' &&
        lv.external.reattach === 'attached' ? r.view : null
    }, 'real async HTTP reattach of all Code views', 8000)
    const attachedMain = findSessionView(view, mainID)
    const partTexts = (attachedMain.external.parts || []).map(p => p.text || '').join('\n')

    await waitUntil(async () => {
      const r = await readView(c2)
      const m = findSessionView(r.view, mainID)
      const texts = (m.external.parts || []).map(p => p.text || '').join('\n')
      return texts.includes('real queue prompt m4') || texts.includes('real synthetic note m4')
    }, 'real restored session history reloaded from server', 8000)
    void partTexts
    report.exercised.async_http_reattach = true
    report.exercised.history_restore = true

    // Usable after attach: steer + edit/save.
    cur = await readView(c2)
    const postSteer = await op(c2, 'code-steer', {
      session: mainID, text: 'real steer after restart m4', base_seq: cur.seq,
    })

    check(postSteer.delivery === 'steer', 'real post-reattach steer delivery mismatch')
    cur = await readView(c2)
    await op(c2, 'apply', { event: [ 'type', '// m4 real post-restore\n' ], base_seq: cur.seq })
    cur = await readView(c2)
    await op(c2, 'save', { base_seq: cur.seq })
    check(Fs.readFileSync(Path.join(work, 'parser.go'), 'utf8').includes('// m4 real post-restore'),
      'real post-restore edit/save failed')
    report.exercised.usable_after_attach = true

    await c2.request({ v: 1, op: 'quit' })
    await c2.close()
    c2 = null
    const ex2 = await svc2.svc.waitExit()

    check(ex2.code === 0, 'real smoke service2 quit exit ' + JSON.stringify(ex2))

    // Secret non-leak in captured service output.
    const allOut = svc1 ? svc1.svc.stdout + svc1.svc.stderr : ''
    const allOut2 = svc2 ? svc2.svc.stdout + svc2.svc.stderr : ''
    const authB64 = srv.auth.slice(6)

    for (const secret of [ srv.password, authB64 ]) {
      check(!allOut.includes(secret) && !allOut2.includes(secret) &&
            !restoreText.includes(secret),
        'real smoke opencode secret leaked into logs/restore')
    }
    report.exercised.secret_non_leak = true

    report.gaps.push('real tool output/diff events need a configured model provider (no provider credentials in this container); covered by fixture + mock HTTP/SSE checks')
    report.gaps.push('real Docker agent-container run unavailable (no docker/podman in container); real local opencode server process is the live validation path')
    console.log('real-smoke: PASS ' + JSON.stringify(report))
  }
  finally {
    for (const c of [ c1, c2 ]) {
      if (c)
        await c.close().catch(() => {})
    }
    for (const s of [ svc1, svc2 ]) {
      if (s && s.svc.exitInfo == null) {
        s.svc.kill('SIGKILL')
        await s.svc.waitExit().catch(() => {})
      }
    }
    if (srv)
      await srv.stop('SIGTERM').catch(() => {})
    try { Fs.rmSync(root, { recursive: true, force: true }) } catch {}
  }
}

main().catch(err => {
  console.error('real-smoke: FAIL ' + String(err && (err.stack || err.message) || err))
  Process.exit(1)
})
