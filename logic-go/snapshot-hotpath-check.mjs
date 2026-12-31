#!/usr/bin/env node

// Todo 025 service snapshot hot-path check/bench (stdlib Node only).
// Usage: node snapshot-hotpath-check.mjs [service-binary] [--bench] [--deltas N]
//
// Covers a synthetic long Code transcript (~N rows) with an active main lane
// and an inactive subagent lane, burst SSE delta streaming, coalesced
// publish counts/final text exactness, windowed view-only event bounds,
// non-editable content_revision stability under editing/Dir navigation,
// typing/Dir-move latency interleaved with the stream, undo/edit sanity,
// cache/trim behavior (inactive tabs carry no window/rows), and token
// non-leak. With --bench it skips the coalescing/publish-count assertions so
// it can also profile a baseline binary for before/after numbers.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Http from 'node:http'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))

let binaryArg = null
let bench = false
let deltas = 5000

for (let i = 2; i < Process.argv.length; i++) {
  const a = Process.argv[ i ]

  if (a === '--bench') {
    bench = true
    continue
  }
  if (a === '--deltas') {
    deltas = Number(Process.argv[ ++i ])
    if (!Number.isInteger(deltas) || deltas < 10)
      fail('bad --deltas value')
    continue
  }
  if (a.startsWith('--'))
    fail('unknown option: ' + a)
  if (binaryArg == null) {
    binaryArg = a
    continue
  }
  fail('unexpected argument: ' + a)
}

const binary = Path.resolve(binaryArg || Path.join(logicDir, '.build', 'trich-service'))
const secret = 'hotpath-mock-password-025'

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function nowMs() {
  return Number(Process.hrtime.bigint() / 1000000n)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function procCpuMs(pid) {
  try {
    const stat = Fs.readFileSync('/proc/' + pid + '/stat', 'utf8')
    const rp = stat.lastIndexOf(')')
    const fields = stat.slice(rp + 2).split(' ')

    return (Number(fields[ 11 ]) + Number(fields[ 12 ])) * 10
  }
  catch {
    return 0
  }
}

function rssKb(pid) {
  try {
    const s = Fs.readFileSync('/proc/' + pid + '/status', 'utf8')
    const m = s.match(/^VmRSS:\s+(\d+)\s+kB/m)

    return m ? Number(m[ 1 ]) : 0
  }
  catch {
    return 0
  }
}

async function waitUntil(fn, desc, timeoutMs = 15000, intervalMs = 5) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    const v = await fn()

    if (v)
      return v
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + desc)
    await sleep(intervalMs)
  }
}

class StdioClient {
  constructor(args, env) {
    this.events = []
    this.eventSeqs = []
    this.eventTotal = 0
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.rawBytes = 0
    this.seq = 0
    this.child = spawn(binary, args, {
      env: { ...Process.env, ...(env || {}) },
      stdio: [ 'pipe', 'pipe', 'pipe' ],
    })
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => resolve({ code, signal }))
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
        this.rawBytes += raw.length + 1
        if (raw.trim() == '')
          continue
        const value = JSON.parse(raw)

        if (value.type === 'event') {
          this.eventTotal++
          this.eventSeqs.push({ seq: value.seq, bytes: raw.length + 1 })
          this.events.push({ value, bytes: raw.length + 1 })
        }
        else
          this.lines.push({ value, raw })
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', c => { this.stderr += c })
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = w.list.findIndex(w.pred)

      if (idx >= 0) {
        const [ v ] = w.list.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(v)
      }
    }
  }

  request(obj, timeoutMs = 15000) {
    const id = obj.id

    this.child.stdin.write(JSON.stringify(obj) + '\n')
    if (this.lines.some(x => x.value.id === id))
      return Promise.resolve(this.lines.splice(this.lines.findIndex(x => x.value.id === id), 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = { list: this.lines, pred: x => x.value && x.value.type === 'response' && x.value.id === id,
                  resolve }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting response ' + id + ' stderr=' + this.stderr.slice(0, 300)))
      }, timeoutMs)

      w.resolve = v => { clearTimeout(timer); resolve(v) }
      this.waiters.push(w)
    })
  }

  async rq(op, fields = {}) {
    const r = await this.request({ v: 1, id: 'r' + (++this.seq), op, ...fields })

    return r.value
  }

  waitEvent(pred, desc, timeoutMs = 15000) {
    const find = () => this.events.findIndex(e => pred(e.value))

    for (;;) {
      const idx = find()

      if (idx >= 0)
        return Promise.resolve(this.events.splice(idx, 1)[ 0 ])
      if (Date.now() > 0 && timeoutMs <= 0)
        fail('timeout waiting event ' + desc)
      break
    }
    const start = Date.now()
    return new Promise((resolve, reject) => {
      const tick = () => {
        const idx = find()

        if (idx >= 0)
          return resolve(this.events.splice(idx, 1)[ 0 ])
        if (Date.now() - start >= timeoutMs)
          return reject(new Error('timeout waiting event ' + desc))
        setTimeout(tick, 5)
      }

      tick()
    })
  }

  async close() {
    await this.rq('quit').catch(() => {})
    this.child.stdin.end()
    return await this.exitPromise
  }
}

function startMock(work, sessions) {
  const expectedAuth = 'Basic ' + Buffer.from('opencode:' + secret).toString('base64')
  const sockets = new Set()
  let sseRes = null
  let connected = false
  const server = Http.createServer((req, res) => {
    const url = new URL(req.url, 'http://127.0.0.1')
    const auth = req.headers.authorization || ''

    req.resume()
    req.on('end', () => {
      if (auth !== expectedAuth) {
        res.writeHead(401, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ error: 'unauthorized' }))
        return
      }
      const p = url.pathname

      if (req.method === 'GET' && p === '/api/event') {
        res.writeHead(200, { 'content-type': 'text/event-stream', 'cache-control': 'no-cache',
                             connection: 'keep-alive' })
        res.write('data: ' + JSON.stringify({ type: 'server.connected', data: {} }) + '\n\n')
        sseRes = res
        connected = true
        res.on('close', () => {
          if (sseRes === res) {
            sseRes = null
            connected = false
          }
        })
        return
      }
      if (req.method === 'GET' && p === '/api/session') {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: sessions }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/') &&
          (p.endsWith('/message') || p.endsWith('/permission') ||
           p.endsWith('/form') || p.endsWith('/question'))) {
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: [] }))
        return
      }
      if (req.method === 'GET' && p.startsWith('/api/session/')) {
        const sid = decodeURIComponent(p.split('/')[ 3 ])
        const s = sessions.find(x => x.id === sid)

        if (!s) {
          res.writeHead(404, { 'content-type': 'application/json' })
          res.end(JSON.stringify({ error: 'not found' }))
          return
        }
        res.writeHead(200, { 'content-type': 'application/json' })
        res.end(JSON.stringify({ data: s }))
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
  const ready = new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', () => resolve(server.address().port))
  })

  return {
    ready,
    get connected() { return connected },
    broadcast(ev) {
      check(sseRes != null, 'mock SSE not connected')
      sseRes.write('data: ' + JSON.stringify(ev) + '\n\n')
    },
    broadcastMany(evs) {
      check(sseRes != null, 'mock SSE not connected')
      let buf = ''

      for (const ev of evs)
        buf += 'data: ' + JSON.stringify(ev) + '\n\n'
      sseRes.write(buf)
    },
    async close() {
      if (sseRes)
        try { sseRes.end() } catch {}
      for (const s of sockets)
        s.destroy()
      await new Promise(resolve => server.close(resolve))
    },
  }
}

function findExt(view, sid) {
  return (view.views || []).find(v => v.kind === 'external-stream' &&
    v.external && v.external.session_id === sid) || null
}

function findExtEvent(ev, sid) {
  if (!ev)
    return null
  if (ev.view)
    return findExt(ev.view, sid)
  const e = ev.view_delta && ev.view_delta.entry
  return e && e.kind === 'external-stream' && e.external &&
    e.external.session_id === sid ? e : null
}

async function main() {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  Fs.mkdirSync(base, { recursive: true })
  const work = Fs.mkdtempSync(Path.join(base, 'trich-hotpath-'))
  Fs.writeFileSync(Path.join(work, 'edit.txt'), 'base\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'other.txt'), 'other\n', 'utf8')
  const sessions = [
    { id: 'ses_long', title: 'Long Main', agent: 'build',
      location: { directory: work }, time: { created: 1 } },
  ]
  const mock = startMock(work, sessions)
  const port = await mock.ready
  const c = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
    '--role', 'command', '--context-id', 'ctx-hotpath',
    '--opencode-url', 'http://127.0.0.1:' + port,
    '--opencode-token-env', 'HOTPATH_MOCK_AUTH',
  ], { HOTPATH_MOCK_AUTH: 'opencode:' + secret })
  let result

  try {
    const hello = await c.rq('hello', {
      protocol: 'trich-context', protocol_version: 1, role: 'command',
      capabilities: [ 'view-window-v1', 'view-only-events', 'view-deltas-v1' ],
    })

    check(hello.ok === true && hello.view_schema === 2, 'windowed hello failed')
    await waitUntil(() => mock.connected, 'mock SSE connected', 4000, 5)
    mock.broadcast({ type: 'session.created', data: {
      sessionID: 'ses_long', title: 'Long Main', agent: 'build',
    } })
    await waitUntil(async () => {
      const r = await c.rq('view')

      return findExt(r.view, 'ses_long') ? r : null
    }, 'discovery of ses_long', 4000, 5)
    const open = await c.rq('open-file', { path: 'edit.txt' })

    check(open.ok === true, 'open edit.txt failed')
    const openDir = await c.rq('open-dir', { path: '.' })

    check(openDir.ok === true, 'open-dir escaped setup failed')
    const dirId = openDir.view_id
    const reopen = await c.rq('open-file', { path: 'edit.txt' })

    check(reopen.ok === true, 'refocus edit.txt failed')
    const subHelloSeq = reopen.seq
    const sub = await c.rq('subscribe', { since_seq: subHelloSeq })

    check(sub.ok === true && sub.view_schema === 2 && sub.view_only_events === true,
          'windowed view-only subscribe failed: ' + JSON.stringify(sub))

    // Long inactive subagent lane (single text.ended event; 5000 lines).
    const subLines = Array.from({ length: deltas }, (_, i) => 'sub ' + i + ' row\n').join('')

    mock.broadcast({ type: 'session.created', data: {
      sessionID: 'ses_sub', parentID: 'ses_long', title: 'Sub lane', agent: 'general',
    } })
    mock.broadcast({ type: 'session.text.started', data: {
      sessionID: 'ses_sub', assistantMessageID: 'sub_msg', ordinal: 0,
    } })
    mock.broadcast({ type: 'session.text.ended', data: {
      sessionID: 'ses_sub', assistantMessageID: 'sub_msg', ordinal: 0, text: subLines,
    } })
    await waitUntil(async () => {
      const r = await c.rq('view')
      const e = findExt(r.view, 'ses_sub')

      return e && e.line_count === deltas + 3 ? r : null
    }, 'inactive subagent rows built', 8000, 5)
    const preSubView = await c.rq('view')
    const subEntry = findExt(preSubView.view, 'ses_sub')

    check(subEntry != null && subEntry.window == null && subEntry.lines == null &&
      (subEntry.rows == null || subEntry.rows.length === 0),
      'inactive windowed subagent carried window/lines/rows')
    check(subEntry.line_count === deltas + 3, 'inactive subagent line_count mismatch: ' +
      subEntry.line_count)

    // Start the active main text part, then burst N deltas and interleave
    // editable typing + Dir move requests while the stream is in flight.
    mock.broadcast({ type: 'session.execution.started', data: { sessionID: 'ses_long' } })
    mock.broadcast({ type: 'session.text.started', data: {
      sessionID: 'ses_long', assistantMessageID: 'msg_burst', ordinal: 0,
    } })
    await waitUntil(async () => {
      const r = await c.rq('view')
      const e = findExt(r.view, 'ses_long')

      return e && e.external.status === 'busy' ? r : null
    }, 'main text part started', 5000, 5)

    const chunks = Array.from({ length: deltas }, (_, i) => 'row ' + i + ' long payload line\n')
    const deltasEvs = chunks.map((chunk, i) => ({
      type: 'session.text.delta',
      data: { sessionID: 'ses_long', assistantMessageID: 'msg_burst', ordinal: 0, delta: chunk },
    }))
    const beforeBurst = await c.rq('view')
    const burstStart = nowMs()
    const burstCpuStart = procCpuMs(c.child.pid)
    const eventStart = c.events.length

    mock.broadcastMany(deltasEvs)
    // Interleave typing and Dir navigation while the burst drains.
    const lat = []
    const typing = (async () => {
      for (let i = 0; i < 6; i++) {
        const t0 = nowMs()
        const r = await c.rq('apply', { event: [ 'type', 'x' ] })

        check(r.ok === true, 'typing during burst failed: ' + JSON.stringify(r).slice(0, 200))
        lat.push({ op: 'apply', ms: nowMs() - t0 })
        await sleep(1)
      }
    })()
    const diring = (async () => {
      for (let i = 0; i < 4; i++) {
        const t1 = nowMs()
        const rr = await c.rq('dir', { view: dirId, action: 'move', delta: 1 })

        check(rr.ok === true, 'dir move during burst failed: ' + JSON.stringify(rr).slice(0, 200))
        lat.push({ op: 'dir-move', ms: nowMs() - t1 })
      }
    })()
    await Promise.all([ typing, diring ])

    // Wait for the burst final state in a windowed update event.
    const finalEv = await waitUntil(async () => {
      for (let i = eventStart; i < c.events.length; i++) {
        const ev = c.events[ i ].value
        const m = findExtEvent(ev, 'ses_long')

        if (m && m.line_count === deltas + 3)
          return ev
      }
      const r = await c.rq('view')
      const m = findExt(r.view, 'ses_long')

      if (m && m.line_count === deltas + 3)
        return null
      return null
    }, 'burst final text in windowed event', 20000, 10)
    const burstMs = nowMs() - burstStart
    const burstCpuMs = procCpuMs(c.child.pid) - burstCpuStart
    const burstPublishes = c.eventTotal - eventStart
    const burstDeltaEvents = c.events.slice(eventStart)
      .filter(e => e.value && e.value.view_delta && !e.value.view).length
    const finalViewResp = await c.rq('view')
    const finalMain = findExt(finalViewResp.view, 'ses_long')

    check(finalMain != null && finalMain.external &&
      Array.isArray(finalMain.external.parts) && finalMain.external.parts.length === 0,
      'windowed final view carried unbounded external parts')
    check(finalMain.line_count === deltas + 3, 'main line_count want ' + (deltas + 2) +
      ' got ' + finalMain.line_count)
    check(finalViewResp.view.buffer && finalViewResp.view.buffer.name === 'edit.txt',
      'focus changed off editable unexpectedly')

    // Editing/undo unaffected.
    const beforeRange = await c.rq('view-range', { path: 'edit.txt', start_line: 0, count: 1 })
    const undo = await c.rq('apply', { event: [ 'key', 'C-/' ] })

    check(undo.ok === true, 'undo failed')
    const afterRange = await c.rq('view-range', { path: 'edit.txt', start_line: 0, count: 1 })

    check(beforeRange.ok === true && beforeRange.lines[0] === 'xxxxxxbase',
          'typed text mismatch before undo: ' + JSON.stringify(beforeRange))
    check(afterRange.ok === true && afterRange.lines[0] === 'xxxxxbase',
          'undo did not remove last typed char: ' + JSON.stringify(afterRange))

    // Revision semantics: external/listing revisions do not change on
    // unrelated editable typing, change on their own content updates.
    const revOf = v => v.window ? v.window.content_revision : v.content_revision
    const revHeld = await c.rq('view')
    const extRev = revOf(findExt(revHeld.view, 'ses_long'))
    const subRev = revOf(findExt(revHeld.view, 'ses_sub'))
    const listEntry = revHeld.view.views.find(v => v.kind === 'listing')
    const listRev = listEntry ? revOf(listEntry) : 0

    for (let i = 0; i < 4; i++) {
      const r = await c.rq('apply', { event: [ 'type', 'y' ] })

      check(r.ok === true, 'revision typing failed')
    }
    const afterType = await c.rq('view')

    if (!bench) {
      check(revOf(findExt(afterType.view, 'ses_long')) === extRev,
            'editable typing advanced external content_revision')
      check(revOf(findExt(afterType.view, 'ses_sub')) === subRev,
            'editable typing advanced inactive subagent content_revision')
      if (listEntry)
        check(revOf(afterType.view.views.find(v => v.id === listEntry.id)) === listRev,
          'editable typing advanced listing content_revision')
    }

    // External delta advances only the external revision.
    mock.broadcast({ type: 'session.text.delta', data: {
      sessionID: 'ses_long', assistantMessageID: 'msg_burst', ordinal: 0, delta: 'one more row\n',
    } })
    await waitUntil(async () => {
      const r = await c.rq('view')
      const m = findExt(r.view, 'ses_long')
      return m && m.line_count === deltas + 4 ? r : null
    }, 'external delta applied', 4000, 5)
    const extAdv = await c.rq('view')
    const extRev2 = revOf(findExt(extAdv.view, 'ses_long'))

    check(findExt(extAdv.view, 'ses_sub').window == null, 'inactive subagent got a window')

    const dirMove = await c.rq('dir', { view: dirId, action: 'move', delta: 1 })
    const le = dirMove.view.views.find(v => v.id === listEntry.id)
    const sort = await c.rq('dir', { view: dirId, action: 'sort', value: 'name-asc' })
    const le2 = sort.view.views.find(v => v.id === listEntry.id)
    const listRev2 = revOf(le2)

    if (!bench) {
      check(extRev2 === extRev + 1, 'external delta revision want ' + (extRev + 1) +
        ' got ' + extRev2)
      check(revOf(le) === listRev, 'dir move changed listing content_revision')
      check(listRev2 === listRev + 1, 'dir sort did not advance listing revision')
    }

    // Active long-transcript Code view: focus it, verify bounded window +
    // actions, then burst more deltas and check windowed updates stay bounded
    // and exact.
    const focus = await c.rq('focus', { session: 'ses_long' })

    check(focus.ok === true, 'focus long Code failed: ' + JSON.stringify(focus).slice(0, 200))
    const activeView = await waitUntil(async () => {
      const r = await c.rq('view')
      const m = findExt(r.view, 'ses_long')

      return m && m.window && Array.isArray(m.rows) && m.rows.length > 0 ? r : null
    }, 'active long Code window', 4000, 5)
    const activeEntry = findExt(activeView.view, 'ses_long')

    check(activeEntry.line_count === deltas + 4, 'active line_count want ' + (deltas + 4) +
      ' got ' + activeEntry.line_count)
    check(activeEntry.window.lines.length <= 256 && activeEntry.rows.length <= 256,
          'active Code window/rows not bounded')
    check(Array.isArray(activeEntry.actions) && activeEntry.actions.some(a => a.op === 'code-prompt'),
          'active Code surface actions missing')
    const rowSel = await c.rq('code-row', { session: 'ses_long', action: 'select', row_id: 'status' })

    check(rowSel.ok === true && rowSel.row_id === 'status' &&
      rowSel.row === deltas + 3, 'active code-row select status stale: ' + JSON.stringify(rowSel).slice(0, 200))
    const activeChunks = Array.from({ length: 200 }, (_, i) => 'active ' + i + ' line\n')
    const activeStart = nowMs()
    const activeCpuStart = procCpuMs(c.child.pid)
    const activeEventStart = c.eventTotal

    mock.broadcastMany(activeChunks.map(chunk => ({
      type: 'session.text.delta',
      data: { sessionID: 'ses_long', assistantMessageID: 'msg_burst', ordinal: 0, delta: chunk },
    })))
    await waitUntil(async () => {
      for (let i = activeEventStart; i < c.events.length; i++) {
        const m = findExtEvent(c.events[ i ].value, 'ses_long')

        if (m && m.window && m.line_count === deltas + 204 &&
          m.window.lines.includes('active 199 line'))
          return true
      }
      return false
    }, 'active burst final exact windowed event', 10000, 5)
    const activeMs = nowMs() - activeStart
    const activeCpuMs = procCpuMs(c.child.pid) - activeCpuStart
    const activePublishes = c.eventTotal - activeEventStart
    const activeDeltaEvents = c.events.slice(activeEventStart)
      .filter(e => e.value && e.value.view_delta && !e.value.view).length
    const activeEventBytes = c.eventSeqs.slice(activeEventStart).reduce((a, e) => a + e.bytes, 0)
    const finalActive = await c.rq('view')
    const finalActiveEntry = findExt(finalActive.view, 'ses_long')

    check(finalActiveEntry.window != null &&
      finalActiveEntry.line_count === deltas + 204 &&
      finalActiveEntry.window.line_count === deltas + 204,
      'active final line_count mismatch: ' + JSON.stringify({
        line: finalActiveEntry.line_count, window: finalActiveEntry.window &&
          finalActiveEntry.window.line_count,
      }))
    check(finalActiveEntry.rows.length <= 256 && finalActiveEntry.window.lines.length <= 256,
          'active final rows/window exceeded cap')
    if (!bench)
      check(activePublishes > 0 && activePublishes < 100,
        'active burst publishes not coalesced: ' + activePublishes)

    // Heavy rich Code transcript with an explicit deep row selection while a
    // second session streams: publishes and scroll responses must not re-wrap
    // or re-render every transcript message part on each update.
    const HEAVY_MESSAGES = 180
    mock.broadcast({ type: 'session.created', data: {
      sessionID: 'ses_heavy', title: 'Heavy Rich', agent: 'build',
    } })
    for (let i = 0; i < HEAVY_MESSAGES; i++) {
      const body = i % 2 === 0
        ? '# Heading ' + i + '\n\nParagraph **bold** and `code ' + i + '` ' +
          'with a ' + 'long '.repeat(30) + 'tail.\n\n- item one\n- item two\n\n' +
          '```go\nfunc f' + i + '() int { return ' + i + ' }\n```\n'
        : 'Plain message ' + i + ' ' + 'word '.repeat(48) + '\n' +
          'continuation '.repeat(12) + '\n'
      mock.broadcast({ type: 'session.text.ended', data: {
        sessionID: 'ses_heavy', assistantMessageID: 'hm' + i, ordinal: 0, text: body,
      } })
    }
    await waitUntil(async () => {
      const r = await c.rq('view')
      const e = findExt(r.view, 'ses_heavy')
      return e && e.line_count > HEAVY_MESSAGES * 4 ? r : null
    }, 'heavy rich transcript built', 15000, 5)
    const heavyFocus = await c.rq('focus', { session: 'ses_heavy' })

    check(heavyFocus.ok === true, 'focus heavy Code failed: ' +
      JSON.stringify(heavyFocus).slice(0, 200))
    const heavyExt = findExt(heavyFocus.view, 'ses_heavy')

    check(heavyExt != null, 'missing focused heavy Code view')
    const heavySel = await c.rq('code-row', {
      session: 'ses_heavy', action: 'select', row_id: 'part:hm178:text:0:0',
    })

    check(heavySel.ok === true, 'heavy code-row select failed: ' +
      JSON.stringify(heavySel).slice(0, 200))
    mock.broadcast({ type: 'session.created', data: {
      sessionID: 'ses_bg', title: 'Background', agent: 'build',
    } })
    mock.broadcast({ type: 'session.text.started', data: {
      sessionID: 'ses_bg', assistantMessageID: 'bgm', ordinal: 0,
    } })
    await waitUntil(async () => {
      const r = await c.rq('view')
      return findExt(r.view, 'ses_bg') ? r : null
    }, 'background session ready', 5000, 5)
    const heavyScrollLat = []
    const heavyStart = nowMs()
    const heavyCpuStart = procCpuMs(c.child.pid)
    const streamer = (async () => {
      for (let i = 0; i < 120; i++) {
        mock.broadcast({ type: 'session.text.delta', data: {
          sessionID: 'ses_bg', assistantMessageID: 'bgm', ordinal: 0,
          delta: 'bg row ' + i + ' ' + 'payload '.repeat(16) + '\n',
        } })
        await sleep(8)
      }
    })()
    const scroller = (async () => {
      for (let i = 0; i < 12; i++) {
        const t0 = nowMs()
        const r = await c.rq('view-scroll', { view: heavyExt.id, y: 20 + (i % 6) * 15 })

        check(r.ok === true, 'heavy view-scroll failed: ' +
          JSON.stringify(r).slice(0, 200))
        heavyScrollLat.push(nowMs() - t0)
        await sleep(20)
      }
    })()
    await Promise.all([ streamer, scroller ])
    let bgLineCount = 0
    await waitUntil(async () => {
      const r = await c.rq('view')
      const b = findExt(r.view, 'ses_bg')

      bgLineCount = b ? b.line_count : 0
      return bgLineCount >= 120 ? r : null
    }, 'background stream completed', 15000, 5)
    const heavyMs = nowMs() - heavyStart
    const heavyCpuMs = procCpuMs(c.child.pid) - heavyCpuStart
    const heavySorted = [ ...heavyScrollLat ].sort((a, b) => a - b)
    const heavyScrollP50 = heavySorted[Math.floor(heavySorted.length / 2)] || 0
    const heavyScrollMax = heavySorted[heavySorted.length - 1] || 0

    if (!bench) {
      check(heavyScrollLat.length === 12, 'heavy scroll probe count mismatch: ' +
        heavyScrollLat.length)
      check(heavyScrollP50 < 40, 'heavy rich Code scroll median stalled: ' +
        heavyScrollP50.toFixed(1) + 'ms')
      check(heavyScrollMax < 150, 'heavy rich Code scroll max stalled: ' +
        heavyScrollMax.toFixed(1) + 'ms')
    }

    // Streaming Markdown on a third live Code buffer while ses_heavy keeps
    // the deep selection: large live Markdown must not reparse/re-render the
    // whole growing message on each coalesced frame.
    mock.broadcast({ type: 'session.created', data: {
      sessionID: 'ses_mdstream', title: 'Markdown Stream', agent: 'build',
    } })
    mock.broadcast({ type: 'session.text.started', data: {
      sessionID: 'ses_mdstream', assistantMessageID: 'mdm', ordinal: 0,
    } })
    await waitUntil(async () => {
      const r = await c.rq('view')
      return findExt(r.view, 'ses_mdstream') ? r : null
    }, 'markdown stream session ready', 5000, 5)
    const MD_CHUNKS = 90
    const mdChunkText = '**bold** and `code` with a long wrapping line ' +
      'word '.repeat(18) + '\n\n'
    const mdFull = '# Streamed Markdown\n\n' + mdChunkText.repeat(MD_CHUNKS)
    const mdStart = nowMs()
    const mdCpuStart = procCpuMs(c.child.pid)
    mock.broadcastMany(Array.from({ length: MD_CHUNKS }, () => ({
      type: 'session.text.delta',
      data: { sessionID: 'ses_mdstream', assistantMessageID: 'mdm', ordinal: 0,
              delta: mdChunkText },
    })))
    let mdLineCount = 0
    await waitUntil(async () => {
      const r = await c.rq('view')
      const m = findExt(r.view, 'ses_mdstream')
      mdLineCount = m ? m.line_count : 0
      return mdLineCount >= MD_CHUNKS ? r : null
    }, 'markdown stream completed', 15000, 5)
    const mdStreamMs = nowMs() - mdStart
    const mdStreamCpuMs = procCpuMs(c.child.pid) - mdCpuStart
    mock.broadcast({ type: 'session.text.ended', data: {
      sessionID: 'ses_mdstream', assistantMessageID: 'mdm', ordinal: 0,
      text: mdFull,
    } })
    mock.broadcast({ type: 'session.idle', data: { sessionID: 'ses_mdstream' } })
    await waitUntil(async () => {
      const r = await c.rq('view')
      const m = findExt(r.view, 'ses_mdstream')
      return m && m.external && m.external.status === 'idle' && m.line_count > 0
        ? r : null
    }, 'markdown stream finalized', 15000, 5)
    if (!bench) {
      check(mdStreamMs < 8000, 'streaming Markdown stalled: ' +
        mdStreamMs.toFixed(1) + 'ms')
    }

    const eventTotal = c.eventTotal
    const burstEventBytes = c.eventSeqs.slice(eventStart).reduce((a, e) => a + e.bytes, 0)
    const outAll = c.stderr + ''
    const rss = rssKb(c.child.pid)
    const payload = {
      deltas,
      coalesced_update_events: burstPublishes,
      coalesced_delta_events: burstDeltaEvents,
      total_update_events: eventTotal,
      coalescing_ratio: burstPublishes ? Number((deltas / burstPublishes).toFixed(1)) : 0,
      burst_event_bytes: burstEventBytes,
      stdout_bytes_total: c.rawBytes,
      burst_ms: Math.round(burstMs * 100) / 100,
      burst_cpu_ms: burstCpuMs,
      active_burst_ms: Math.round(activeMs * 100) / 100,
      active_burst_cpu_ms: activeCpuMs,
      active_publishes: activePublishes,
      active_delta_events: activeDeltaEvents,
      active_event_bytes: activeEventBytes,
      active_line_count: finalActiveEntry.line_count,
      active_window_lines: finalActiveEntry.window.lines.length,
      rss_mb: Math.round(rss / 102.4) / 10,
      max_request_ms: Math.round(Math.max(...lat.map(x => x.ms)) * 100) / 100,
      avg_request_ms: Math.round((lat.reduce((a, x) => a + x.ms, 0) / lat.length) * 100) / 100,
      requests: lat,
      heavy_stream_ms: Math.round(heavyMs * 100) / 100,
      heavy_stream_cpu_ms: Math.round(heavyCpuMs * 100) / 100,
      heavy_scroll_p50_ms: Math.round(heavyScrollP50 * 100) / 100,
      heavy_scroll_max_ms: Math.round(heavyScrollMax * 100) / 100,
      heavy_scroll_requests: heavyScrollLat.length,
      bg_line_count: bgLineCount,
      streaming_md_ms: Math.round(mdStreamMs * 100) / 100,
      streaming_md_cpu_ms: Math.round(mdStreamCpuMs * 100) / 100,
      streaming_md_lines: mdLineCount,
      ext_revision: extRev2,
      listing_revision: listRev2,
    }

    console.log('snapshot-hotpath-check: metrics ' + JSON.stringify(payload))
    result = payload
    if (!bench) {
      check(burstPublishes > 0 && burstPublishes < Math.max(20, deltas / 4),
            'events were not coalesced: ' + burstPublishes + ' for ' + deltas + ' deltas')
      check(burstDeltaEvents > 0,
            'streaming delta events did not use compact view_delta payloads')
      check(activeDeltaEvents > 0,
            'focused Code stream did not publish compact view_delta events')
      check(payload.max_request_ms < 2000,
            'typing/Dir request stalled under stream: ' + payload.max_request_ms + 'ms')
      check(payload.rss_mb < 256, 'RSS over bound: ' + payload.rss_mb + 'MiB')
    }
    check(!outAll.includes(secret), 'secret leaked to stderr')
    check(!JSON.stringify(finalViewResp).includes(secret), 'secret leaked into view')
    console.log('snapshot-hotpath-check: PASS long transcript burst/coalesce/revisions/inactive/typing/Dir')
  }
  finally {
    await c.close().catch(() => {})
    await mock.close().catch(() => {})
    try { Fs.rmSync(work, { recursive: true, force: true }) } catch {}
  }
  return result
}

main().catch(err => {
  console.error('snapshot-hotpath-check: FAIL ' + (err && err.stack || err))
  Process.exit(1)
})
