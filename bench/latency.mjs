#!/usr/bin/env node

// Interactive latency harness (todo 009).
//
// Drives the real trich-host event loop with deterministic timed input
// actions (--latency-bench) and reads the host's compact --latency-samples
// JSONL recorder. Each scenario has its own headless Weston (default
// 2000x1200 logical at scale 2 = 4000x2400 shm buffer), Go context service,
// runtime dir and fixtures under a temp directory. Normal host logs and
// PPM/redraw behavior are left as shipped.
//
// The harness reports timing informationally and asserts structural facts:
// samples complete, injected input counts match, no dropped inputs/frames,
// repeat runs succeed, and no typed text/paths/secrets leak into samples.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Http from 'node:http'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const toolUrl = Url.fileURLToPath(import.meta.url)
const benchDir = Path.dirname(toolUrl)
const repoRootDir = Path.dirname(benchDir)
const repoDir = repoRootDir
const defaultHost = Path.join(repoRootDir, 'host-wayland', 'trich-host')
const defaultService = Path.join(repoRootDir, 'logic-go', 'trich-service')
const schema = 'trich-interactive-latency/v1'
const defaultWidth = 2000
const defaultHeight = 1200
const defaultScale = 2
const clockTicks = 100
const clampTmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

let cleaned = 0
let keepTempGlobal = 0
let runTemp = ''
const activeChildren = []

function round
(value, digits = 3) {
  if (typeof value != 'number' || Number.isFinite(value) == false)
    return null
  const scale = 10 ** digits

  return Math.round(value * scale) / scale
}

function sleep
(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function cleanup
() {
  if (cleaned)
    return
  cleaned = 1
  for (const child of activeChildren) {
    try {
      Process.kill(-child.pid, 'SIGKILL')
    }
    catch {
    }
    try {
      child.kill('SIGKILL')
    }
    catch {
    }
  }
  if (runTemp && Fs.existsSync(runTemp) && keepTempGlobal == 0) {
    try {
      Fs.rmSync(runTemp, { recursive: true, force: true })
    }
    catch {
    }
  }
}

Process.on('exit', cleanup)
for (const sig of [ 'SIGINT', 'SIGTERM' ]) {
  Process.on(sig, () => {
                      cleanup()
                      Process.exit(128)
                    })
}

function usage
() {
  return `usage: latency.mjs [options]

Options:
  --json PATH        write full JSON results (schema ${schema})
  --digest PATH      write compact digest JSON (schema trich-interactive-latency-digest/v1)
  --repeat N         repeat each selected scenario N times (default 1)
  --only SPEC        only scenarios whose name contains SPEC (repeatable/comma)
  --list             list selected scenario names and exit
  --host PATH        trich-host binary (default ${defaultHost})
  --service PATH     trich-service wrapper (default ${defaultService})
  --width N          logical width for main scenarios (default ${defaultWidth})
  --height N         logical height (default ${defaultHeight})
  --scale N          output scale (default ${defaultScale})
  --use-display      drive an existing WAYLAND_DISPLAY seat instead of headless Weston
  --keep-temp        keep fixture temp dir/logs (default remove on success)
  --verbose          print extra command/log diagnostics
  --help             this message

Timing is informational; structural assertions (counts, dropped=0, repeat)
determine exit status: 0 ok, 1 structural failure or host error, 2 bad args.`
}

function parseArgs
(argv) {
  const opts = {
    json: null,
    digest: null,
    repeat: 1,
    only: [],
    list: 0,
    host: defaultHost,
    service: defaultService,
    width: defaultWidth,
    height: defaultHeight,
    scale: defaultScale,
    useDisplay: 0,
    keepTemp: 0,
    verbose: 0
  }

  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]

    if (a == '--help' || a == '-h') {
      opts.help = 1
      continue
    }
    if (a == '--json') {
      opts.json = argv[++i]
      if (!opts.json)
        throw new Error('--json needs a path')
      continue
    }
    if (a == '--digest') {
      opts.digest = argv[++i]
      if (!opts.digest)
        throw new Error('--digest needs a path')
      continue
    }
    if (a == '--repeat') {
      opts.repeat = Number(argv[++i])
      if (Number.isInteger(opts.repeat) == false || opts.repeat < 1)
        throw new Error('--repeat must be positive integer')
      continue
    }
    if (a == '--only') {
      const v = argv[++i]

      if (!v)
        throw new Error('--only needs a scenario spec')
      opts.only.push(...v.split(','))
      continue
    }
    if (a == '--list') {
      opts.list = 1
      continue
    }
    if (a == '--host') {
      opts.host = Path.resolve(argv[++i] || '')
      continue
    }
    if (a == '--service') {
      opts.service = Path.resolve(argv[++i] || '')
      continue
    }
    if (a == '--width') {
      opts.width = Number(argv[++i])
      continue
    }
    if (a == '--height') {
      opts.height = Number(argv[++i])
      continue
    }
    if (a == '--scale') {
      opts.scale = Number(argv[++i])
      continue
    }
    if (a == '--use-display') {
      opts.useDisplay = 1
      continue
    }
    if (a == '--keep-temp') {
      opts.keepTemp = 1
      continue
    }
    if (a == '--verbose') {
      opts.verbose = 1
      continue
    }
    if (a == 'run' || a == 'baseline')
      continue
    throw new Error('unknown option: ' + a)
  }
  if (Number.isFinite(opts.width) == false || opts.width < 64 || opts.width > 4096)
    throw new Error('bad --width')
  if (Number.isFinite(opts.height) == false || opts.height < 32 || opts.height > 4096)
    throw new Error('bad --height')
  if (Number.isInteger(opts.scale) == false || opts.scale < 1 || opts.scale > 4)
    throw new Error('bad --scale')
  return opts
}

function makeStats
(values) {
  const xs = values.filter(v => typeof v == 'number' && Number.isFinite(v)).sort((a, b) => a - b)
  const n = xs.length

  if (n == 0)
    return { n: 0, p50_ms: null, p95_ms: null, p99_ms: null, max_ms: null, min_ms: null }
  const at = (p) => {
    const idx = Math.min(n - 1, Math.max(0, Math.ceil(p * n) - 1))

    return xs[idx]
  }

  return {
    n,
    min_ms: round(xs[0]),
    p50_ms: round(at(0.5)),
    p95_ms: round(at(0.95)),
    p99_ms: round(at(0.99)),
    max_ms: round(xs[n - 1])
  }
}

function readProcCpuTicks
(pid) {
  try {
    const raw = Fs.readFileSync('/proc/' + pid + '/stat', 'utf8')
    const close = raw.lastIndexOf(')')
    const rest = raw.slice(close + 2).trim().split(/\s+/)
    const utime = Number(rest[11])
    const stime = Number(rest[12])

    if (Number.isFinite(utime) == false || Number.isFinite(stime) == false)
      return null
    return utime + stime
  }
  catch {
    return null
  }
}

function readProcRssBytes
(pid) {
  try {
    const raw = Fs.readFileSync('/proc/' + pid + '/status', 'utf8')
    const m = raw.match(/^VmRSS:\s+(\d+)\s+kB/m)
    const h = raw.match(/^VmHWM:\s+(\d+)\s+kB/m)

    return {
      rss: m ? Number(m[1]) * 1024 : null,
      hwm: h ? Number(h[1]) * 1024 : null
    }
  }
  catch {
    return { rss: null, hwm: null }
  }
}

function readTail
(path, maxBytes = 131072) {
  try {
    const fd = Fs.openSync(path, 'r')
    const st = Fs.fstatSync(fd)
    const size = Math.min(st.size, maxBytes)
    const buf = Buffer.alloc(size)

    Fs.readSync(fd, buf, 0, size, Math.max(0, st.size - size))
    Fs.closeSync(fd)
    return buf.toString('utf8')
  }
  catch {
    return ''
  }
}

async function waitFor
(fn, timeoutMs, intervalMs = 15) {
  const deadline = Date.now() + timeoutMs

  while (Date.now() < deadline) {
    const v = fn()

    if (v)
      return v
    await sleep(intervalMs)
  }
  return null
}

function rmSync
(path) {
  try {
    Fs.rmSync(path, { recursive: true, force: true })
  }
  catch {
  }
}

function killGroup
(child, sig = 'SIGTERM') {
  if (!child || !child.pid)
    return
  try {
    Process.kill(-child.pid, sig)
  }
  catch {
  }
  try {
    child.kill(sig)
  }
  catch {
  }
}

function waitExit
(child, timeoutMs) {
  return new Promise((resolve) => {
    if (!child || child.exitCode != null || child.signalCode != null) {
      resolve({ code: child ? child.exitCode : null, signal: child ? child.signalCode : null })
      return
    }
    let done = 0
    const timer = setTimeout(() => {
      if (done)
        return
      done = 1
      killGroup(child, 'SIGKILL')
      resolve({ code: null, signal: 'SIGKILL', timedOut: 1 })
    }, timeoutMs)

    child.once('exit', (code, signal) => {
      if (done)
        return
      done = 1
      clearTimeout(timer)
      resolve({ code, signal, timedOut: 0 })
    })
  })
}

function makeFixture
(root, opts) {
  const files = Path.join(root, 'files')
  const smallDir = Path.join(root, 'dir-small')
  const largeDir = Path.join(root, 'dir-large')

  Fs.mkdirSync(files, { recursive: true })
  Fs.mkdirSync(Path.join(root, 'home', '.config'), { recursive: true })
  Fs.mkdirSync(smallDir, { recursive: true })
  Fs.mkdirSync(Path.join(smallDir, 'sub'), { recursive: true })
  Fs.mkdirSync(Path.join(smallDir, 'sub', 'deep'), { recursive: true })
  Fs.mkdirSync(largeDir, { recursive: true })

  const smallLines = [ 'package fixture', '', 'func small(x int) int {' ]

  for (let i = 0; i < 32; i++)
    smallLines.push('  // deterministic small file line ' + i + ' / return x + ' + i)
  smallLines.push('  return x', '}', '')
  Fs.writeFileSync(Path.join(root, 'small.go'), smallLines.join('\n'))

  const largeParts = [ 'package fixture\n\n' ]
  let largeBytes = largeParts[0].length
  let line = 0

  while (largeBytes < 1024 * 1024) {
    const s = 'func large' + line + '(x int) int { return x + ' + line + ' } // deterministic large line\n'

    largeParts.push(s)
    largeBytes += s.length
    line++
  }
  Fs.writeFileSync(Path.join(root, 'large.go'), largeParts.join(''))

  for (const name of [ 'alpha.go', 'beta.go', 'gamma.txt', 'notes.txt', 'readme.md' ])
    Fs.writeFileSync(Path.join(smallDir, name), 'fixture ' + name + '\n')
  Fs.writeFileSync(Path.join(smallDir, 'sub', 'util.go'), 'package sub\n')
  Fs.writeFileSync(Path.join(smallDir, 'sub', 'deep', 'leaf.go'), 'package deep\n')

  // ~5k-root-entry dir plus a nested tree (watcher-active scenario).
  for (let i = 0; i < 5000; i++)
    Fs.writeFileSync(Path.join(largeDir, 'f' + String(i).padStart(5, '0') + '.txt'), 'x')
  for (let d = 0; d < 8; d++) {
    const nd = Path.join(largeDir, 'n' + String(d).padStart(2, '0'), 'inner')
    Fs.mkdirSync(nd, { recursive: true })
    for (let k = 0; k < 100; k++)
      Fs.writeFileSync(Path.join(nd, 'entry-' + k + '.txt'), 'nested')
  }

  // Long Code transcript fixtures (main ~5.2k rows, inactive subagent tab
  // ~500 rows), served by a local mock opencode HTTP/SSE server.
  const mainMessages = []
  const subMessages = []

  for (let i = 0; i < 250; i++) {
    const out = []

    for (let j = 0; j < 20; j++)
      out.push('history output ' + i + '-' + j + ' deterministic transcript line text')
    mainMessages.push({
      id: 'msg_main_' + i,
      sessionID: 'ses_cockpit',
      type: 'assistant',
      time: { created: 1700000000000 + i },
      content: [ {
        type: 'tool',
        id: 'tool_main_' + i,
        name: 'bash',
        state: {
          status: 'completed',
          input: { command: 'printf line-' + i },
          content: [ { type: 'text', text: out.join('\n') } ],
          metadata: {}
        }
      } ]
    })
  }
  for (let i = 0; i < 50; i++) {
    const out = []

    for (let j = 0; j < 10; j++)
      out.push('subagent output ' + i + '-' + j)
    subMessages.push({
      id: 'msg_sub_' + i,
      sessionID: 'ses_sub',
      type: 'assistant',
      time: { created: 1700000100000 + i },
      content: [ {
        type: 'tool',
        id: 'tool_sub_' + i,
        name: 'grep',
        state: {
          status: 'completed',
          input: { pattern: 'x' },
          content: [ { type: 'text', text: out.join('\n') } ],
          metadata: {}
        }
      } ]
    })
  }
  const location = { directory: root }
  const fixture = {
    root,
    files,
    smallDir,
    largeDir,
    sessions: {
      main: { id: 'ses_cockpit', title: 'Cockpit main', agent: 'build', time: { created: 1 }, location },
      sub: { id: 'ses_sub', parentID: 'ses_cockpit', title: 'Subagent tab', agent: 'explore', time: { created: 2 }, location }
    },
    bodySessionList: JSON.stringify({ data: [] }),
    bodyMain: JSON.stringify({ data: mainMessages }),
    bodySub: JSON.stringify({ data: subMessages })
  }

  fixture.bodySessionList = JSON.stringify({ data: [ fixture.sessions.main, fixture.sessions.sub ] })
  fixture.bodyMainSession = JSON.stringify({ data: fixture.sessions.main })
  fixture.bodySubSession = JSON.stringify({ data: fixture.sessions.sub })
  return fixture
}

function buildStreamEvents
() {
  const events = []

  events.push({ type: 'session.execution.started', data: { sessionID: 'ses_cockpit' } })
  events.push({ type: 'session.text.started', data: { sessionID: 'ses_cockpit', assistantMessageID: 'msg_stream_text', ordinal: 0 } })
  events.push({ type: 'session.reasoning.started', data: { sessionID: 'ses_cockpit', assistantMessageID: 'msg_stream_reason', ordinal: 0 } })
  events.push({ type: 'session.tool.input.started', data: { sessionID: 'ses_cockpit', assistantMessageID: 'msg_stream_text', id: 'stream_tool', name: 'edit' } })
  for (let i = 0; i < 40; i++) {
    if (i % 3 == 0) {
      events.push({
        type: 'session.reasoning.delta',
        data: { sessionID: 'ses_cockpit', assistantMessageID: 'msg_stream_reason', ordinal: 0, delta: 'reasoning delta ' + i + '; ' }
      })
    }
    else if (i % 4 == 0) {
      events.push({
        type: 'session.tool.input.delta',
        data: { sessionID: 'ses_cockpit', assistantMessageID: 'msg_stream_text', id: 'stream_tool', delta: '{"line":' + i + ',"text":"chunk"} ' }
      })
    }
    else {
      events.push({
        type: 'session.text.delta',
        data: { sessionID: 'ses_cockpit', assistantMessageID: 'msg_stream_text', ordinal: 0, delta: 'stream delta ' + i + ' ' }
      })
    }
  }
  events.push({
    type: 'session.text.ended',
    data: { sessionID: 'ses_cockpit', assistantMessageID: 'msg_stream_text', ordinal: 0, text: 'streamed text complete' }
  })
  events.push({
    type: 'session.reasoning.ended',
    data: { sessionID: 'ses_cockpit', assistantMessageID: 'msg_stream_reason', ordinal: 0, text: 'streamed reasoning complete' }
  })
  events.push({
    type: 'session.tool.input.ended',
    data: { sessionID: 'ses_cockpit', assistantMessageID: 'msg_stream_text', id: 'stream_tool', text: '{"line":40,"text":"chunk"}' }
  })
  events.push({ type: 'session.execution.succeeded', data: { sessionID: 'ses_cockpit' } })
  return events
}

function startMockOpencode
(fixture) {
  const streamEvents = buildStreamEvents()
  let streamRes = null
  let streamTimer = null
  let streamDone = null
  const stats = { sse_connections: 0, events_sent: 0 }

  const server = Http.createServer((req, res) => {
    const u = new URL(req.url, 'http://127.0.0.1')
    const p = u.pathname

    if (p == '/api/event') {
      res.writeHead(200, {
        'Content-Type': 'text/event-stream',
        'Cache-Control': 'no-cache',
        Connection: 'keep-alive'
      })
      res.flushHeaders()
      res.write(': connected\n\n')
      streamRes = res
      stats.sse_connections++
      res.on('close', () => {
                            if (streamRes == res)
                              streamRes = null
                          })
      return
    }
    let body = '{"data":[]}'

    if (p == '/api/session')
      body = fixture.bodySessionList
    else if (p == '/api/session/ses_cockpit')
      body = fixture.bodyMainSession
    else if (p == '/api/session/ses_sub')
      body = fixture.bodySubSession
    else if (p == '/api/session/ses_cockpit/message')
      body = fixture.bodyMain
    else if (p == '/api/session/ses_sub/message')
      body = fixture.bodySub
    else if (p == '/api/session/ses_cockpit/permission' || p == '/api/session/ses_cockpit/form' || p == '/api/session/ses_cockpit/question')
      body = '{"data":[]}'
    else if (p == '/api/session/ses_sub/permission' || p == '/api/session/ses_sub/form' || p == '/api/session/ses_sub/question')
      body = '{"data":[]}'
    res.writeHead(200, { 'Content-Type': 'application/json' })
    res.end(body)
  })

  return new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', () => {
      const port = server.address().port
      const api = {
        url: 'http://127.0.0.1:' + port,
        stats,
        waitForStream(timeoutMs = 5000) {
          return waitFor(() => streamRes != null, timeoutMs)
        },
        startStream(intervalMs = 20) {
          if (streamTimer || streamDone)
            return
          let idx = 0

          streamDone = new Promise((resolveDone) => {
            const writeNext = () => {
              if (!streamRes || idx >= streamEvents.length) {
                streamTimer = null
                resolveDone()
                return
              }
              const ev = streamEvents[idx++]
              const payload = 'data: ' + JSON.stringify(ev) + '\n\n'

              try {
                streamRes.write(payload)
                stats.events_sent++
              }
              catch {
              }
              streamTimer = setTimeout(writeNext, intervalMs)
            }

            writeNext()
          })
        },
        async stopStream() {
          if (streamTimer) {
            clearTimeout(streamTimer)
            streamTimer = null
          }
          if (streamRes) {
            try {
              streamRes.end()
            }
            catch {
            }
            streamRes = null
          }
          if (streamDone) {
            await streamDone
            streamDone = null
          }
        },
        close() {
          if (streamTimer) {
            clearTimeout(streamTimer)
            streamTimer = null
          }
          try {
            server.close()
          }
          catch {
          }
        }
      }

      resolve(api)
    })
  })
}

function benchFromActions
(actions) {
  const lines = []
  const labels = []
  let cum = 0

  for (const a of actions) {
    cum += a.delay || 0
    const suffix = a.arg ? ' ' + a.arg : ''

    lines.push(String(a.delay || 0) + ' ' + a.kind + suffix)
    if (a.kind != 'finish')
      labels.push({ kind: a.kind, label: a.label || a.kind })
  }
  return { text: lines.join('\n') + '\n', labels, injected: labels.length }
}

function typingActions
(count, delay, startDelay, finishDelay, text) {
  const actions = []
  const chars = text || 'abcdefghijklmnopqrstuvwxyz0123456789'

  for (let i = 0; i < count; i++) {
    actions.push({
      kind: 'text',
      arg: chars[i % chars.length],
      delay: i == 0 ? startDelay : delay,
      label: 'type'
    })
  }
  actions.push({ kind: 'finish', delay: finishDelay })
  return actions
}

function scenarioTemplates
(opts) {
  const mainGeom = { width: opts.width, height: opts.height, scale: opts.scale }
  const smallGeom = { width: 1024, height: 640, scale: 1 }
  const both = [ 'legacy', 'windowed' ]
  const list = []
  const add = (name, spec) => {
    list.push({ name, geometry: mainGeom, modes: both, setup: [], actions: [], ...spec })
  }
  const addModes = (base, spec) => {
    for (const mode of spec.modes || both)
      add(base + '-' + mode, { ...spec, mode })
  }

  addModes('typing-smallfile', {
    file: 'small.go',
    setup: [ 'open-file small.go' ],
    actions: typingActions(32, 10, 20, 220)
  })
  addModes('typing-largefile', {
    file: 'large.go',
    setup: [ 'open-file large.go' ],
    actions: typingActions(20, 10, 20, 260)
  })
  addModes('repeat-key-smallfile', {
    file: 'small.go',
    setup: [ 'open-file small.go' ],
    expectsRepeats: 1,
    actions: [
      { kind: 'rawkey', arg: '30 down', delay: 10, label: 'key-down' },
      { kind: 'rawkey', arg: '30 up', delay: 1000, label: 'key-up' },
      { kind: 'finish', delay: 150 }
    ]
  })
  addModes('repeat-key-largefile', {
    file: 'large.go',
    setup: [ 'open-file large.go' ],
    expectsRepeats: 1,
    actions: [
      { kind: 'rawkey', arg: '30 down', delay: 20, label: 'key-down' },
      { kind: 'rawkey', arg: '30 up', delay: 1000, label: 'key-up' },
      { kind: 'finish', delay: 180 }
    ]
  })
  addModes('dir-small', {
    setup: [ 'open-dir dir-small' ],
    actions: [
      { kind: 'keyseq', arg: 'n', delay: 10, label: 'dir-move' },
      { kind: 'keyseq', arg: 'n', delay: 20, label: 'dir-move' },
      { kind: 'keyseq', arg: 'p', delay: 20, label: 'dir-move' },
      { kind: 'keyseq', arg: 'p', delay: 20, label: 'dir-move' },
      { kind: 'dir', arg: 'up', delay: 25, label: 'dir-up' },
      { kind: 'dir', arg: 'back', delay: 25, label: 'dir-back' },
      { kind: 'dir', arg: 'select 0', delay: 25, label: 'dir-select' },
      { kind: 'dir', arg: 'open', delay: 25, label: 'dir-open' },
      { kind: 'finish', delay: 250 }
    ]
  })
  addModes('dir-large-watcher', {
    setup: [ 'open-dir dir-large' ],
    watcher: 1,
    actions: [
      { kind: 'keyseq', arg: 'n', delay: 10, label: 'dir-move' },
      { kind: 'keyseq', arg: 'n', delay: 25, label: 'dir-move' },
      { kind: 'keyseq', arg: 'n', delay: 25, label: 'dir-move' },
      { kind: 'keyseq', arg: 'p', delay: 25, label: 'dir-move' },
      { kind: 'keyseq', arg: 'p', delay: 25, label: 'dir-move' },
      { kind: 'dir', arg: 'up', delay: 30, label: 'dir-up' },
      { kind: 'dir', arg: 'back', delay: 30, label: 'dir-back' },
      { kind: 'dir', arg: 'select 0', delay: 30, label: 'dir-select' },
      { kind: 'dir', arg: 'open', delay: 30, label: 'dir-open' },
      { kind: 'finish', delay: 350 }
    ]
  })
  addModes('scroll-large', {
    file: 'large.go',
    setup: [ 'open-file large.go' ],
    actions: [
      { kind: 'keyseq', arg: 'Page_Down', delay: 10, label: 'scroll' },
      { kind: 'keyseq', arg: 'Page_Down', delay: 30, label: 'scroll' },
      { kind: 'keyseq', arg: 'Page_Down', delay: 30, label: 'scroll' },
      { kind: 'keyseq', arg: 'Page_Down', delay: 30, label: 'scroll' },
      { kind: 'keyseq', arg: 'Page_Up', delay: 30, label: 'scroll' },
      { kind: 'keyseq', arg: 'Page_Up', delay: 30, label: 'scroll' },
      { kind: 'finish', delay: 250 }
    ]
  })
  addModes('cockpit-edit', {
    file: 'small.go',
    setup: [ 'open-file small.go' ],
    code: 1,
    load: 1,
    actions: typingActions(24, 15, 250, 600, 'cockpit-edit-marker-ZqNoLeak9')
  })
  addModes('cockpit-dir', {
    setup: [ 'open-dir dir-small' ],
    code: 1,
    load: 1,
    actions: [
      { kind: 'keyseq', arg: 'n', delay: 250, label: 'dir-move' },
      { kind: 'keyseq', arg: 'n', delay: 30, label: 'dir-move' },
      { kind: 'keyseq', arg: 'n', delay: 30, label: 'dir-move' },
      { kind: 'keyseq', arg: 'p', delay: 30, label: 'dir-move' },
      { kind: 'keyseq', arg: 'p', delay: 30, label: 'dir-move' },
      { kind: 'dir', arg: 'up', delay: 30, label: 'dir-up' },
      { kind: 'dir', arg: 'back', delay: 30, label: 'dir-back' },
      { kind: 'finish', delay: 700 }
    ]
  })
  addModes('code-stream-only', {
    setup: [ 'focus ses_cockpit' ],
    code: 1,
    load: 1,
    actions: [ { kind: 'finish', delay: 1500 } ]
  })
  addModes('typing-largefile-nosyntax', {
    modes: [ 'legacy' ],
    file: 'large.go',
    syntax: 'none',
    setup: [ 'open-file large.go' ],
    actions: typingActions(16, 10, 20, 250)
  })
  addModes('typing-largefile-lexical', {
    modes: [ 'legacy' ],
    file: 'large.go',
    syntax: 'lexical',
    setup: [ 'open-file large.go' ],
    actions: typingActions(16, 10, 20, 250)
  })
  addModes('typing-smallfile-1024', {
    modes: [ 'legacy' ],
    geometry: smallGeom,
    file: 'small.go',
    setup: [ 'open-file small.go' ],
    actions: typingActions(24, 10, 20, 200)
  })
  return list
}

function scenarioSelected
(name, only) {
  if (only.length == 0)
    return true
  for (const spec of only)
    if (name.includes(spec))
      return true
  return false
}

async function startWeston
(scenarioDir, geometry) {
  const runtime = Path.join(scenarioDir, 'runtime')
  const log = Path.join(scenarioDir, 'weston.log')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  const weston = spawn('setsid', [
    'weston',
    '--backend=headless-backend.so',
    '--socket=wayland-test',
    '--use-pixman',
    '--no-config',
    '--idle-time=0',
    '--width=' + geometry.width,
    '--height=' + geometry.height,
    '--scale=' + geometry.scale,
    '--log=' + log
  ], {
    env: { ...Process.env, XDG_RUNTIME_DIR: runtime },
    stdio: 'ignore',
    detached: true
  })

  activeChildren.push(weston)
  const sock = Path.join(runtime, 'wayland-test')
  const ready = await waitFor(() => Fs.existsSync(sock), 5000, 25)

  if (!ready)
    throw new Error('weston socket did not appear')
  return { runtime, log, child: weston, sock }
}

async function startService
(scenarioDir, serviceBin, fixture, scenario, mock, workRoot) {
  const runtime = Path.join(scenarioDir, 'runtime')
  const sock = Path.join(runtime, 'context.sock')
  const token = Path.join(runtime, 'token')
  const out = Path.join(scenarioDir, 'svc.out')
  const err = Path.join(scenarioDir, 'svc.err')
  const fdOut = Fs.openSync(out, 'w')
  const fdErr = Fs.openSync(err, 'w')
  const args = [
    '--service', 'socket',
    '--runtime-dir', runtime,
    '--work', workRoot || fixture.root,
    '--context-id', 'latency-' + scenario.name,
    '--role', 'command',
    '--subscribe-queue', '8',
    '--response-queue', '64',
    '--dir-watch-interval', scenario.watcher ? '200' : '0'
  ]

  if (scenario.code)
    args.push('--opencode-url', mock.url)
  const child = spawn(serviceBin, args, {
    env: Process.env,
    stdio: [ 'ignore', fdOut, fdErr ]
  })

  activeChildren.push(child)
  const ready = await waitFor(() => Fs.existsSync(sock) && Fs.existsSync(token), 8000, 20)

  Fs.closeSync(fdOut)
  Fs.closeSync(fdErr)
  if (!ready) {
    const tail = readTail(err, 4096)

    killGroup(child, 'SIGTERM')
    throw new Error('service socket/token did not appear: ' + tail.trim().slice(-400))
  }
  return { child, runtime, sock, token, out, err }
}

async function runOne
(scenario, opts, fixture, runIndex) {
  const scenarioDir = Path.join(runTemp, scenario.dirName + '-r' + runIndex)

  Fs.mkdirSync(scenarioDir, { recursive: true })
  const mock = scenario.code ? await startMockOpencode(fixture) : null
  let weston = null
  let waylandRuntime = null
  let waylandDisplay = null

  if (opts.useDisplay) {
    waylandRuntime = Process.env.XDG_RUNTIME_DIR
    waylandDisplay = Process.env.WAYLAND_DISPLAY
    if (!waylandRuntime || !waylandDisplay) {
      if (mock)
        mock.close()
      throw new Error('--use-display needs inherited XDG_RUNTIME_DIR and WAYLAND_DISPLAY')
    }
  }
  else {
    weston = await startWeston(scenarioDir, scenario.geometry)
    waylandRuntime = weston.runtime
    waylandDisplay = 'wayland-test'
  }
  // Watcher-active scenarios use an isolated empty workspace root so the
  // persistent startup Dir watcher cannot observe harness files or the large
  // fixture tree during startup; the scenario opens dir-large by absolute path.
  const watcherRoot = scenario.watcher ? Path.join(scenarioDir, 'watch-root') : null
  if (watcherRoot)
    Fs.mkdirSync(watcherRoot, { recursive: true })
  const service = await startService(scenarioDir, opts.service, fixture, scenario, mock,
    watcherRoot || fixture.root)

  if (mock) {
    const connected = await mock.waitForStream(5000)

    if (!connected) {
      if (weston)
        killGroup(weston.child, 'SIGTERM')
      killGroup(service.child, 'SIGTERM')
      mock.close()
      throw new Error('mock opencode SSE never connected')
    }
  }

  const bench = benchFromActions(scenario.actions)
  const benchPath = Path.join(scenarioDir, 'bench.txt')
  const samplesPath = Path.join(scenarioDir, 'latency.jsonl')
  const scriptPath = Path.join(scenarioDir, 'setup.txt')
  const hostOut = Path.join(scenarioDir, 'host.out')
  const hostErr = Path.join(scenarioDir, 'host.err')

  Fs.writeFileSync(benchPath, bench.text)
  const setupLines = scenario.setup.map(line =>
    scenario.watcher ? line.replace(/\bdir-large\b/g, fixture.largeDir) : line)
  Fs.writeFileSync(scriptPath, setupLines.join('\n') + (setupLines.length ? '\n' : ''))

  const hostArgs = [
    '--socket', service.sock,
    '--token-file', service.token,
    '--role', 'edit',
    '--width', String(scenario.geometry.width),
    '--height', String(scenario.geometry.height),
    '--latency-samples', samplesPath,
    '--latency-bench', benchPath,
    '--quiet-log'
  ]

  if (scenario.setup.length)
    hostArgs.push('--script', scriptPath)
  if (scenario.mode == 'windowed')
    hostArgs.push('--windowed-view')
  if (scenario.syntax == 'none')
    hostArgs.push('--no-syntax')
  else if (scenario.syntax == 'lexical')
    hostArgs.push('--lexical-syntax')

  const home = Path.join(fixture.root, 'home')
  const hostEnv = {
    ...Process.env,
    XDG_RUNTIME_DIR: waylandRuntime,
    WAYLAND_DISPLAY: waylandDisplay,
    HOME: home,
    XDG_CONFIG_HOME: Path.join(home, '.config'),
    XCURSOR_SIZE: '',
    XCURSOR_THEME: '',
    DBUS_SESSION_BUS_ADDRESS: '',
    XDG_CURRENT_DESKTOP: '',
    TRICH_LATENCY_WATCHER: scenario.watcher ? '1' : '0',
    TRICH_LATENCY_LOAD: scenario.load ? '1' : '0'
  }

  const hostFdOut = Fs.openSync(hostOut, 'w')
  const hostFdErr = Fs.openSync(hostErr, 'w')
  const host = spawn(opts.host, hostArgs, {
    env: hostEnv,
    stdio: [ 'ignore', hostFdOut, hostFdErr ]
  })

  activeChildren.push(host)
  Fs.closeSync(hostFdOut)
  Fs.closeSync(hostFdErr)

  const hostStart = performance.now()
  const cpuStart = readProcCpuTicks(service.child.pid)
  const rssStart = readProcRssBytes(service.child.pid)
  let rssPeak = rssStart.rss || 0
  let hwmPeak = rssStart.hwm || 0
  const resourceTimer = setInterval(() => {
    const sample = readProcRssBytes(service.child.pid)

    if (sample.rss != null && sample.rss > rssPeak)
      rssPeak = sample.rss
    if (sample.hwm != null && sample.hwm > hwmPeak)
      hwmPeak = sample.hwm
  }, 20)
  let streamStarted = 0
  let streamError = null

  if (mock) {
    // Wait for the event-loop bench marker (setup script finished) and both
    // Code views loaded, then start streaming deltas into the active session.
    const benchStartSeen = await waitFor(() => {
      const out = readTail(hostOut, 262144)

      return out.includes('info latency_bench_start') ? 1 : 0
    }, 8000, 15)
    const viewsSeen = await waitFor(() => {
      const out = readTail(hostOut, 524288)

      return out.includes('session=ses_cockpit') && out.includes('session=ses_sub') ? 1 : 0
    }, 8000, 15)

    if (!benchStartSeen || !viewsSeen) {
      streamError = 'host bench/views readiness not reached (bench=' + benchStartSeen + ' views=' + viewsSeen + ')'
    }
    else {
      mock.startStream(20)
      streamStarted = 1
    }
  }

  const exit = await waitExit(host, 20000)

  clearInterval(resourceTimer)
  const wallMs = performance.now() - hostStart
  const cpuEnd = readProcCpuTicks(service.child.pid)
  const rssEnd = readProcRssBytes(service.child.pid)

  if (rssEnd.rss != null && rssEnd.rss > rssPeak)
    rssPeak = rssEnd.rss
  if (rssEnd.hwm != null && rssEnd.hwm > hwmPeak)
    hwmPeak = rssEnd.hwm

  if (mock) {
    await mock.stopStream()
    mock.close()
  }

  const serviceCpuMs = cpuStart != null && cpuEnd != null
    ? ((cpuEnd - cpuStart) * 1000) / clockTicks
    : null
  const serviceResources = {
    cpu_ms: round(serviceCpuMs, 1),
    rss_start_bytes: rssStart.rss,
    rss_end_bytes: rssEnd.rss,
    rss_peak_bytes: rssPeak || null,
    vmhwm_bytes: hwmPeak || null,
    rss_delta_bytes: rssStart.rss != null && rssPeak ? rssPeak - rssStart.rss : null
  }

  if (weston) {
    killGroup(weston.child, 'SIGTERM')
    const westonExit = await waitExit(weston.child, 3000)

    if (westonExit.timedOut == false && westonExit.code == null)
      killGroup(weston.child, 'SIGKILL')
  }
  killGroup(service.child, 'SIGTERM')
  const serviceExit = await waitExit(service.child, 2000)

  if (serviceExit.timedOut || serviceExit.code == null)
    killGroup(service.child, 'SIGKILL')

  const errors = []
  const hostOutText = readTail(hostOut, 4 * 1024 * 1024)
  const hostErrText = readTail(hostErr, 256 * 1024)
  const rawSamples = Fs.existsSync(samplesPath) ? Fs.readFileSync(samplesPath, 'utf8') : ''
  let records = []

  if (exit.code != 0)
    errors.push('host exit code=' + exit.code + ' signal=' + exit.signal + (exit.timedOut ? ' timedOut=1' : ''))
  if (streamError)
    errors.push(streamError)
  if (!hostOutText.includes('reason=latency_bench_done'))
    errors.push('host did not log latency_bench_done')
  if (!hostErrText.includes('stage ready '))
    errors.push('host did not log stage ready')
  for (const line of rawSamples.split('\n')) {
    if (!line.trim())
      continue
    try {
      records.push(JSON.parse(line))
    }
    catch {
      errors.push('bad JSONL sample line')
      break
    }
  }
  const responseErrors = (hostOutText.match(/^info service_response .*ok=0/gm) || []).length
  const serviceConflicts = (hostOutText.match(/^info service_response .*ok=0 .*code=conflict/gm) || []).length
  const retryLines = (hostOutText.match(/^info host_input_retry /gm) || []).length
  const summaryLine = (hostOutText.match(/^info host_input_summary .*$/m) || [])[0] || ''
  const queueCounters = {}

  for (const m of summaryLine.matchAll(/([a-z_]+)=([^\s]+)/g)) {
    const raw = m[2]

    queueCounters[m[1]] = /^-?[0-9]+(\.[0-9]+)?$/.test(raw) ? Number(raw) : raw
  }
  const meta = records.find(r => r.kind == 'latency_meta')
  const frames = records.filter(r => r.kind == 'frame')
  const inputs = records.filter(r => r.kind == 'input')

  if (!meta)
    errors.push('missing latency_meta')
  else {
    if (meta.schema != 'trich-latency/v1')
      errors.push('meta schema mismatch')
    if (meta.dropped_inputs != 0)
      errors.push('dropped_inputs=' + meta.dropped_inputs)
    if (meta.dropped_frames != 0)
      errors.push('dropped_frames=' + meta.dropped_frames)
    if (meta.inputs != inputs.length)
      errors.push('meta.inputs=' + meta.inputs + ' input lines=' + inputs.length)
    if (meta.frames != frames.length)
      errors.push('meta.frames=' + meta.frames + ' frame lines=' + frames.length)
    if (meta.mode != scenario.mode)
      errors.push('meta.mode=' + meta.mode + ' expected=' + scenario.mode)
    const wantBufW = scenario.geometry.width * scenario.geometry.scale
    const wantBufH = scenario.geometry.height * scenario.geometry.scale

    if (opts.useDisplay) {
      if (meta.width <= 0 || meta.height <= 0 || meta.scale <= 0 ||
          meta.buffer_width != meta.width * meta.scale ||
          meta.buffer_height != meta.height * meta.scale)
        errors.push('real-display geometry invalid ' + meta.width + 'x' + meta.height + '@' + meta.scale +
                    ' buffer=' + meta.buffer_width + 'x' + meta.buffer_height)
    }
    else {
      if (meta.width != scenario.geometry.width || meta.height != scenario.geometry.height ||
          meta.scale != scenario.geometry.scale) {
        errors.push('meta geometry mismatch ' + meta.width + 'x' + meta.height + '@' + meta.scale)
      }
      if (meta.buffer_width != wantBufW || meta.buffer_height != wantBufH)
        errors.push('meta buffer=' + meta.buffer_width + 'x' + meta.buffer_height + ' expected=' + wantBufW + 'x' + wantBufH)
    }
    if (meta.watcher != (scenario.watcher ? 1 : 0))
      errors.push('meta watcher mismatch')
    if (meta.load != (scenario.load ? 1 : 0))
      errors.push('meta load mismatch')
    if (scenario.expectsRepeats && meta.inputs == 0)
      errors.push('expected repeat inputs')
  }

  const benchInputs = inputs.filter(r => r.source == 'bench')
  const scriptInputs = inputs.filter(r => r.source == 'script')
  const repeatInputs = inputs.filter(r => r.source == 'repeat')

  if (benchInputs.length != bench.injected)
    errors.push('bench input count=' + benchInputs.length + ' injected=' + bench.injected)
  if (scenario.expectsRepeats && repeatInputs.length < 2)
    errors.push('repeat inputs=' + repeatInputs.length + ' expected >=2')
  if (scenario.code) {
    if (!meta || meta.external_events <= 0)
      errors.push('no external events recorded')
    if (frames.filter(f => f.external).length < 1)
      errors.push('no external frames recorded')
    if (streamStarted == 0)
      errors.push('stream was not started')
  }
  else if (meta && meta.external_events != 0)
    errors.push('unexpected external events=' + meta.external_events)

  const secretNeedles = [
    fixture.root,
    scenarioDir,
    'small.go',
    'large.go',
    'dir-small',
    'dir-large',
    'ZqNoLeak9',
    'cockpit-edit-marker'
  ]

  for (const needle of secretNeedles) {
    if (rawSamples.includes(needle))
      errors.push('sensitive string leaked into samples: ' + needle)
  }

  const labeled = benchInputs.map((it, idx) => ({ input: it, label: (bench.labels[idx] || {}).label || 'other' }))
  const run = {
    ok: errors.length == 0,
    errors,
    run: runIndex,
    exit_code: exit.code,
    host_wall_ms: round(wallMs, 1),
    host_timed_out: exit.timedOut ? 1 : 0,
    inputs: inputs.length,
    script_inputs: scriptInputs.length,
    bench_inputs: benchInputs.length,
    repeat_inputs: repeatInputs.length,
    injected_inputs: bench.injected,
    frames: frames.length,
    external_frames: frames.filter(f => f.external).length,
    external_events: meta ? meta.external_events : 0,
    service_conflicts: serviceConflicts,
    service_response_errors: responseErrors,
    input_retries: queueCounters.retries != null ? queueCounters.retries : retryLines,
    input_conflicts: queueCounters.conflicts != null ? queueCounters.conflicts : serviceConflicts,
    input_fallbacks: queueCounters.fallbacks || 0,
    input_exhausted: queueCounters.exhausted || 0,
    input_dropped: queueCounters.dropped || 0,
    input_backpressure: queueCounters.backpressure || 0,
    input_queue: queueCounters,
    meta,
    service: serviceResources,
    stream_started: streamStarted,
    samples: records
  }

  if (opts.verbose) {
    run.bench_labels = labeled.map(x => x.label)
    run.host_out_path = hostOut
    run.host_err_path = hostErr
  }

  if (!opts.keepTemp) {
    // Keep failed scenario dirs for diagnosis when verbose; otherwise clean.
    if (errors.length == 0)
      rmSync(scenarioDir)
  }
  return run
}

function metricsFor
(inputs, frames, labels, filter) {
  const selected = []

  for (let i = 0; i < inputs.length; i++) {
    const label = labels && labels[i] ? labels[i].label : 'all'
    const it = inputs[i]

    if (filter && filter(it, label) == false)
      continue
    selected.push({ it, label })
  }
  const metric = (key) => makeStats(selected.map(({ it }) => it[key]))
  const frameRender = makeStats(frames.map(f => f.render_ms))
  const frameFlush = makeStats(frames.map(f => f.flush_ms))
  const frameDone = makeStats(frames.map(f => f.frame_done_ms))
  const extLag = makeStats(frames.filter(f => f.external && typeof f.ext_view_to_commit_ms == 'number').map(f => f.ext_view_to_commit_ms))
  let fps = null
  const extFrames = frames.filter(f => f.external && typeof f.t_ms == 'number').sort((a, b) => a.t_ms - b.t_ms)

  if (extFrames.length >= 2) {
    const span = extFrames[extFrames.length - 1].t_ms - extFrames[0].t_ms

    if (span > 0)
      fps = round(((extFrames.length - 1) * 1000) / span, 2)
  }
  return {
    inputs: selected.length,
    queue_ms: metric('queue_ms'),
    svc_rtt_ms: metric('svc_rtt_ms'),
    svc_view_ms: metric('svc_view_ms'),
    svc_total_ms: metric('svc_total_ms'),
    redraw_wait_ms: metric('redraw_wait_ms'),
    frame_wait_ms: metric('frame_wait_ms'),
    render_ms: metric('render_ms'),
    commit_ms: metric('commit_ms'),
    input_to_commit_ms: metric('input_to_commit_ms'),
    input_to_frame_ms: metric('input_to_frame_ms'),
    commit_to_frame_ms: metric('commit_to_frame_ms'),
    frame_render_ms: frameRender,
    frame_flush_ms: frameFlush,
    frame_done_ms: frameDone,
    frame_ext_view_to_commit_ms: extLag,
    frame_external_fps: fps,
    frames: frames.length,
    external_frames: extFrames.length
  }
}

function aggregateScenario
(scenario, runs, opts) {
  const allInputs = []
  const allFrames = []
  const allLabels = []
  const runSummaries = []
  let allOk = 1

  for (const run of runs) {
    if (run.ok == false)
      allOk = 0
    const benchInputs = run.samples.filter(r => r.kind == 'input' && r.source == 'bench')
    const frameLines = run.samples.filter(r => r.kind == 'frame')

    for (let i = 0; i < benchInputs.length; i++) {
      allInputs.push(benchInputs[i])
      allLabels.push({ label: (run.benchLabels || []).length ? run.benchLabels[i] : 'bench' })
    }
    for (const f of frameLines)
      allFrames.push(f)
    runSummaries.push({
      run: run.run,
      ok: run.ok ? 1 : 0,
      errors: run.errors,
      host_wall_ms: run.host_wall_ms,
      inputs: run.inputs,
      bench_inputs: run.bench_inputs,
      repeat_inputs: run.repeat_inputs,
      frames: run.frames,
      external_frames: run.external_frames,
      external_events: run.external_events,
      service_conflicts: run.service_conflicts || 0,
      service_response_errors: run.service_response_errors || 0,
      input_retries: run.input_retries || 0,
      input_conflicts: run.input_conflicts || 0,
      input_fallbacks: run.input_fallbacks || 0,
      input_exhausted: run.input_exhausted || 0,
      input_dropped: run.input_dropped || 0,
      input_backpressure: run.input_backpressure || 0,
      input_queue: run.input_queue || null,
      dropped_inputs: run.meta ? run.meta.dropped_inputs : null,
      dropped_frames: run.meta ? run.meta.dropped_frames : null,
      meta_inputs: run.meta ? run.meta.inputs : null,
      meta_frames: run.meta ? run.meta.frames : null,
      host_timed_out: run.host_timed_out || 0,
      service_cpu_ms: run.service.cpu_ms,
      service_rss_peak_bytes: run.service.rss_peak_bytes,
      service_rss_delta_bytes: run.service.rss_delta_bytes,
      meta: run.meta
    })
  }
  // Re-map labels using action labels stored on scenario (deterministic).
  const actionLabels = benchFromActions(scenario.actions).labels

  for (let i = 0; i < allInputs.length; i++)
    allLabels[i] = { label: actionLabels[i % Math.max(1, actionLabels.length)] ? actionLabels[i % Math.max(1, actionLabels.length)].label : 'bench' }

  const cpuValues = runs.map(r => r.service.cpu_ms).filter(v => v != null)
  const rssPeaks = runs.map(r => r.service.rss_peak_bytes).filter(v => v != null)
  const rssDeltas = runs.map(r => r.service.rss_delta_bytes).filter(v => v != null)
  const metrics = {
    all: metricsFor(allInputs, allFrames, allLabels, null),
    groups: {}
  }
  const groupNames = new Set(allLabels.map(l => l.label).filter(Boolean))

  for (const g of groupNames)
    metrics.groups[g] = metricsFor(allInputs, allFrames, allLabels, (it, label) => label == g)
  const repeats = []
  const repeatFrames = []

  for (const run of runs) {
    for (const it of run.samples)
      if (it.kind == 'input' && it.source == 'repeat')
        repeats.push(it)
  }
  if (repeats.length)
    metrics.repeat = metricsFor(repeats, repeatFrames, null, null)

  return {
    name: scenario.name,
    mode: scenario.mode,
    geometry: scenario.geometry,
    syntax: scenario.syntax || 'normal',
    watcher: scenario.watcher ? 1 : 0,
    load: scenario.load ? 1 : 0,
    code: scenario.code ? 1 : 0,
    setup: scenario.setup,
    injected_inputs: benchFromActions(scenario.actions).injected,
    ok: allOk ? 1 : 0,
    runs: runSummaries,
    service: {
      cpu_ms_median: round(makeStats(cpuValues).p50_ms, 1),
      cpu_ms_max: round(makeStats(cpuValues).max_ms, 1),
      rss_peak_bytes_max: rssPeaks.length ? Math.max(...rssPeaks) : null,
      rss_delta_bytes_max: rssDeltas.length ? Math.max(...rssDeltas) : null,
      conflicts_max: Math.max(0, ...runs.map(r => r.service_conflicts || 0)),
      response_errors_max: Math.max(0, ...runs.map(r => r.service_response_errors || 0)),
      retries_max: Math.max(0, ...runs.map(r => r.input_retries || 0)),
      input_conflicts_max: Math.max(0, ...runs.map(r => r.input_conflicts || 0)),
      fallbacks_max: Math.max(0, ...runs.map(r => r.input_fallbacks || 0)),
      exhausted_max: Math.max(0, ...runs.map(r => r.input_exhausted || 0)),
      input_dropped_max: Math.max(0, ...runs.map(r => r.input_dropped || 0))
    },
    metrics
  }
}

function sanitizePath
(value) {
  if (typeof value != 'string')
    return value
  if (value == repoDir)
    return '.'
  if (value.startsWith(repoDir + '/'))
    return Path.relative(repoDir, value)
  if (value.startsWith('/tmp/') || value.startsWith(clampTmpBase + '/'))
    return '<tmp>/' + Path.basename(value)
  if (value.startsWith('/home/') || value.startsWith('/root/'))
    return '<home>/' + Path.basename(value)
  if (value.startsWith('/'))
    return '<path>/' + Path.basename(value)
  return value
}

function sanitizeHarnessArgs
(argv) {
  const pathFlags = new Set([ '--json', '--digest', '--host', '--service' ])
  const out = []

  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]

    out.push(a)
    if (pathFlags.has(a) && i + 1 < argv.length) {
      const v = argv[++i]

      if (a == '--json')
        out.push('<json>')
      else if (a == '--digest')
        out.push('<digest>')
      else
        out.push(sanitizePath(v))
      continue
    }
    for (const flag of [ '--json=', '--digest=', '--host=', '--service=' ]) {
      if (a.startsWith(flag)) {
        const v = a.slice(flag.length)
        const name = flag.slice(0, -1)

        out[out.length - 1] = name + '=' + (name == '--json' ? '<json>' :
          (name == '--digest' ? '<digest>' : sanitizePath(v)))
      }
    }
  }
  return out
}

function sanitizeErrorText
(text) {
  if (typeof text != 'string')
    return text
  let out = text

  if (runTemp)
    out = out.split(runTemp).join('<tmp>')
  if (repoDir)
    out = out.split(repoDir).join('<repo>')
  return out.replace(/(^|[\s'"=(])\/(?:home|root)\/[^\s'"):]+/g, '$1<home>')
    .replace(/(^|[\s'"=(])\/tmp\/[^\s'"):]+/g, '$1<tmp>')
}

function readMeta
() {
  const meta = {
    timestamp: new Date().toISOString(),
    hostname: Os.hostname(),
    platform: Process.platform,
    release: Os.release(),
    arch: Process.arch,
    cpus: Os.cpus().length,
    cpuModel: (Os.cpus()[0] || {}).model || null,
    memTotalBytes: Os.totalmem(),
    loadavgAtStart: Os.loadavg(),
    loadavgAtEnd: null,
    node: Process.version,
    gitHead: null,
    gitStatus: null,
    display: Process.env.WAYLAND_DISPLAY || null,
    headlessWeston: 1
  }
  try {
    const head = spawnSync('git', [ '-C', repoDir, 'rev-parse', 'HEAD' ], { encoding: 'utf8' })
    const status = spawnSync('git', [ '-C', repoDir, 'status', '--porcelain' ], { encoding: 'utf8' })
    const weston = spawnSync('weston', [ '--version' ], { encoding: 'utf8' })

    meta.gitHead = head.status == 0 ? head.stdout.trim() : null
    meta.gitStatus = status.status == 0 ? (status.stdout.trim() ? 'dirty' : 'clean') : null
    meta.westonVersion = weston.status == 0 ? (weston.stdout || weston.stderr).trim() : null
  }
  catch {
  }
  return meta
}

function compactStats
(st) {
  if (!st || typeof st != 'object')
    return st
  return {
    n: st.n,
    p50_ms: st.p50_ms,
    p95_ms: st.p95_ms,
    p99_ms: st.p99_ms,
    max_ms: st.max_ms
  }
}

function compactMetricSet
(metrics) {
  const one = (m) => {
    const out = {}

    for (const [ k, v ] of Object.entries(m)) {
      if (v && typeof v == 'object' && 'p50_ms' in v)
        out[k] = compactStats(v)
      else
        out[k] = v
    }
    return out
  }
  const res = {
    all: one(metrics.all),
    groups: {}
  }

  for (const [ k, v ] of Object.entries(metrics.groups || {}))
    res.groups[k] = one(v)
  if (metrics.repeat)
    res.repeat = one(metrics.repeat)
  return res
}

function makeDigest
(result) {
  const meta = result.meta

  return {
    schema: 'trich-interactive-latency-digest/v1',
    sourceSchema: result.schema,
    meta: {
      timestamp: meta.timestamp,
      hostname: meta.hostname,
      platform: meta.platform,
      release: meta.release,
      arch: meta.arch,
      cpus: meta.cpus,
      cpuModel: meta.cpuModel,
      memTotalBytes: meta.memTotalBytes,
      loadavgAtStart: meta.loadavgAtStart,
      loadavgAtEnd: meta.loadavgAtEnd,
      node: meta.node,
      gitHead: meta.gitHead,
      gitStatus: meta.gitStatus,
      display: meta.display,
      headlessWeston: meta.headlessWeston,
      westonVersion: meta.westonVersion,
      harnessArgs: meta.harnessArgs,
      repeat: meta.repeat,
      geometry: meta.geometry,
      elapsed_ms: meta.elapsed_ms,
      fixtureCleaned: meta.fixtureCleaned
    },
    ok: result.ok,
    scenarios: result.scenarios.map((s) => ({
      name: s.name,
      mode: s.mode,
      geometry: s.geometry,
      syntax: s.syntax,
      watcher: s.watcher,
      load: s.load,
      code: s.code,
      injected_inputs: s.injected_inputs,
      ok: s.ok,
      runs: s.runs.map((r) => ({
        run: r.run,
        ok: r.ok,
        errors: (r.errors || []).map(sanitizeErrorText),
        host_wall_ms: r.host_wall_ms,
        host_timed_out: r.host_timed_out,
        inputs: r.inputs,
        bench_inputs: r.bench_inputs,
        repeat_inputs: r.repeat_inputs,
        frames: r.frames,
        external_frames: r.external_frames,
        external_events: r.external_events,
        service_conflicts: r.service_conflicts,
        service_response_errors: r.service_response_errors,
        input_retries: r.input_retries,
        input_conflicts: r.input_conflicts,
        input_fallbacks: r.input_fallbacks,
        input_exhausted: r.input_exhausted,
        input_dropped: r.input_dropped,
        input_backpressure: r.input_backpressure,
        input_queue: r.input_queue,
        dropped_inputs: r.dropped_inputs,
        dropped_frames: r.dropped_frames,
        meta_inputs: r.meta_inputs,
        meta_frames: r.meta_frames,
        service_cpu_ms: r.service_cpu_ms,
        service_rss_peak_bytes: r.service_rss_peak_bytes,
        service_rss_delta_bytes: r.service_rss_delta_bytes,
        meta: r.meta ? {
          schema: r.meta.schema,
          mode: r.meta.mode,
          width: r.meta.width,
          height: r.meta.height,
          scale: r.meta.scale,
          buffer_width: r.meta.buffer_width,
          buffer_height: r.meta.buffer_height,
          watcher: r.meta.watcher,
          load: r.meta.load,
          syntax: r.meta.syntax,
          inputs: r.meta.inputs,
          frames: r.meta.frames,
          dropped_inputs: r.meta.dropped_inputs,
          dropped_frames: r.meta.dropped_frames,
          external_events: r.meta.external_events
        } : null
      })),
      service: s.service,
      metrics: compactMetricSet(s.metrics)
    }))
  }
}

function printSummary
(result) {
  const cols = [
    'scenario', 'mode', 'in', 'queue p95', 'svc p95', 'render p95',
    'toCommit p95', 'toFrame p95', 'frames', 'svcCPU', 'svcRSS', 'conf', 'ok'
  ]

  console.log(cols.join(' | '))
  for (const s of result.scenarios) {
    const m = s.metrics.all
    const fmt = (v) => v == null ? '-' : String(round(v, 2))

    console.log([
      s.name,
      s.mode,
      String(m.inputs),
      fmt(m.queue_ms.p95_ms),
      fmt(m.svc_total_ms.p95_ms),
      fmt(m.render_ms.p95_ms),
      fmt(m.input_to_commit_ms.p95_ms),
      fmt(m.input_to_frame_ms.p95_ms),
      String(s.metrics.all.frames),
      s.service.cpu_ms_median == null ? '-' : String(round(s.service.cpu_ms_median, 1)),
      s.service.rss_peak_bytes_max == null ? '-' : String(round(s.service.rss_peak_bytes_max / 1048576, 1)),
      String(s.service.conflicts_max || 0),
      s.ok ? 'PASS' : 'FAIL'
    ].join(' | '))
  }
  console.log('overall: ' + (result.ok ? 'PASS' : 'FAIL') + ' scenarios=' + result.scenarios.length)
}

async function main
() {
  let opts

  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (e) {
    console.error('latency: ' + e.message)
    console.error(usage())
    return 2
  }
  if (opts.help) {
    console.log(usage())
    return 0
  }
  if (!Fs.existsSync(opts.host))
    throw new Error('host binary not found: ' + opts.host)
  if (!Fs.existsSync(opts.service))
    throw new Error('service wrapper not found: ' + opts.service)

  const all = scenarioTemplates(opts)

  for (const s of all)
    s.name = s.name + (s.mode ? '' : '')
  const selected = all.filter(s => scenarioSelected(s.name, opts.only))

  if (selected.length == 0) {
    console.error('latency: no scenarios selected')
    return 2
  }
  if (opts.list) {
    for (const s of selected)
      console.log(s.name)
    return 0
  }
  const loadavgStart = Os.loadavg()

  keepTempGlobal = opts.keepTemp
  runTemp = Fs.mkdtempSync(Path.join(clampTmpBase, 'lat-'))
  selected.forEach((s, i) => {
                           s.dirName = 's' + i
                         })
  // Keep scenario run/log output outside the service workspace root so the
  // persistent startup Dir watcher cannot observe harness files as external
  // changes during watcher-active scenarios.
  const fixture = makeFixture(Path.join(runTemp, 'fixture'), opts)
  const started = performance.now()
  const results = []

  for (const scenario of selected) {
    const runs = []

    for (let r = 0; r < opts.repeat; r++) {
      if (opts.verbose)
        console.error('latency: run ' + scenario.name + ' repeat ' + (r + 1) + '/' + opts.repeat)
      let run

      try {
        run = await runOne(scenario, opts, fixture, r)
      }
      catch (e) {
        run = {
          ok: 0,
          errors: [ 'harness exception: ' + e.message ],
          run: r,
          exit_code: null,
          host_wall_ms: null,
          host_timed_out: 0,
          inputs: 0,
          script_inputs: 0,
          bench_inputs: 0,
          repeat_inputs: 0,
          injected_inputs: benchFromActions(scenario.actions).injected,
          frames: 0,
          external_frames: 0,
          external_events: 0,
          meta: null,
          service: { cpu_ms: null, rss_peak_bytes: null, rss_delta_bytes: null },
          stream_started: 0,
          samples: []
        }
      }
      runs.push(run)
      if (run.ok == 0 && opts.verbose) {
        console.error('latency: FAIL ' + scenario.name + ' run ' + r + ': ' + run.errors.join('; '))
        if (run.host_out_path)
          console.error('  out=' + run.host_out_path + ' err=' + run.host_err_path)
      }
    }
    results.push(aggregateScenario(scenario, runs, opts))
  }
  const elapsed = performance.now() - started
  const meta = readMeta()

  meta.loadavgAtStart = loadavgStart
  meta.loadavgAtEnd = Os.loadavg()
  meta.harnessArgs = sanitizeHarnessArgs(Process.argv.slice(2))
  meta.headlessWeston = opts.useDisplay ? 0 : 1
  meta.repeat = opts.repeat
  meta.geometry = { width: opts.width, height: opts.height, scale: opts.scale }
  meta.elapsed_ms = round(elapsed, 1)
  meta.fixtureCleaned = opts.keepTemp ? 0 : 1
  meta.tempDir = opts.keepTemp ? runTemp : null
  const result = {
    schema,
    meta,
    ok: results.every(s => s.ok == 1),
    scenarios: results
  }

  printSummary(result)
  if (opts.json) {
    Fs.mkdirSync(Path.dirname(Path.resolve(opts.json)), { recursive: true })
    Fs.writeFileSync(opts.json, JSON.stringify(result, null, 2) + '\n')
    console.log('json: ' + opts.json)
  }
  if (opts.digest) {
    Fs.mkdirSync(Path.dirname(Path.resolve(opts.digest)), { recursive: true })
    Fs.writeFileSync(opts.digest, JSON.stringify(makeDigest(result), null, 2) + '\n')
    console.log('digest: ' + opts.digest)
  }
  if (!opts.keepTemp) {
    rmSync(runTemp)
    runTemp = ''
  }
  else {
    console.log('temp kept: ' + runTemp)
  }
  return result.ok ? 0 : 1
}

main().then((code) => {
  Process.exitCode = code
}).catch((e) => {
  console.error('latency: ' + (e && e.stack || e))
  Process.exitCode = 1
})
